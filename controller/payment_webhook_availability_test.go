package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/setting"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81/webhook"
	"github.com/waffo-com/waffo-go/config"
	"github.com/waffo-com/waffo-go/core"
	"gorm.io/gorm"
)

func confirmPaymentComplianceForTest(t *testing.T) {
	t.Helper()
	paymentSetting := operation_setting.GetPaymentSetting()
	originalConfirmed := paymentSetting.ComplianceConfirmed
	originalTermsVersion := paymentSetting.ComplianceTermsVersion
	t.Cleanup(func() {
		paymentSetting.ComplianceConfirmed = originalConfirmed
		paymentSetting.ComplianceTermsVersion = originalTermsVersion
	})
	paymentSetting.ComplianceConfirmed = true
	paymentSetting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
}

func TestStripeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPISecret := setting.StripeApiSecret
	originalWebhookSecret := setting.StripeWebhookSecret
	originalPriceID := setting.StripePriceId
	t.Cleanup(func() {
		setting.StripeApiSecret = originalAPISecret
		setting.StripeWebhookSecret = originalWebhookSecret
		setting.StripePriceId = originalPriceID
	})

	setting.StripeWebhookSecret = ""
	setting.StripeApiSecret = "sk_test_123"
	setting.StripePriceId = "price_123"
	require.False(t, isStripeWebhookEnabled())

	setting.StripeWebhookSecret = "whsec_test"
	require.True(t, isStripeWebhookEnabled())

	setting.StripePriceId = ""
	require.False(t, isStripeWebhookEnabled())
}

func TestCreemWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPIKey := setting.CreemApiKey
	originalProducts := setting.CreemProducts
	originalWebhookSecret := setting.CreemWebhookSecret
	t.Cleanup(func() {
		setting.CreemApiKey = originalAPIKey
		setting.CreemProducts = originalProducts
		setting.CreemWebhookSecret = originalWebhookSecret
	})

	setting.CreemWebhookSecret = ""
	setting.CreemApiKey = "creem_api_key"
	setting.CreemProducts = `[{"productId":"prod_123"}]`
	require.False(t, isCreemWebhookEnabled())

	setting.CreemWebhookSecret = "creem_secret"
	require.True(t, isCreemWebhookEnabled())

	setting.CreemProducts = "[]"
	require.False(t, isCreemWebhookEnabled())
}

func TestWaffoWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalEnabled := setting.WaffoEnabled
	originalSandbox := setting.WaffoSandbox
	originalAPIKey := setting.WaffoApiKey
	originalPrivateKey := setting.WaffoPrivateKey
	originalPublicCert := setting.WaffoPublicCert
	originalSandboxAPIKey := setting.WaffoSandboxApiKey
	originalSandboxPrivateKey := setting.WaffoSandboxPrivateKey
	originalSandboxPublicCert := setting.WaffoSandboxPublicCert
	t.Cleanup(func() {
		setting.WaffoEnabled = originalEnabled
		setting.WaffoSandbox = originalSandbox
		setting.WaffoApiKey = originalAPIKey
		setting.WaffoPrivateKey = originalPrivateKey
		setting.WaffoPublicCert = originalPublicCert
		setting.WaffoSandboxApiKey = originalSandboxAPIKey
		setting.WaffoSandboxPrivateKey = originalSandboxPrivateKey
		setting.WaffoSandboxPublicCert = originalSandboxPublicCert
	})

	setting.WaffoEnabled = true
	setting.WaffoSandbox = false
	setting.WaffoApiKey = ""
	setting.WaffoPrivateKey = "private"
	setting.WaffoPublicCert = "public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoApiKey = "api"
	require.True(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = false
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = true
	setting.WaffoSandbox = true
	setting.WaffoSandboxApiKey = ""
	setting.WaffoSandboxPrivateKey = "sandbox_private"
	setting.WaffoSandboxPublicCert = "sandbox_public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoSandboxApiKey = "sandbox_api"
	require.True(t, isWaffoWebhookEnabled())
}

func TestWaffoPancakeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalMerchantID := setting.WaffoPancakeMerchantID
	originalPrivateKey := setting.WaffoPancakePrivateKey
	originalProductID := setting.WaffoPancakeProductID
	t.Cleanup(func() {
		setting.WaffoPancakeMerchantID = originalMerchantID
		setting.WaffoPancakePrivateKey = originalPrivateKey
		setting.WaffoPancakeProductID = originalProductID
	})

	// Presence of all three credentials enables the gateway. Webhook public
	// keys are bundled in the SDK and there is no separate Enabled toggle —
	// clear any of the three fields to disable.
	setting.WaffoPancakeMerchantID = ""
	setting.WaffoPancakePrivateKey = "private"
	setting.WaffoPancakeProductID = "product"
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeMerchantID = "merchant"
	require.True(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = ""
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = "product"
	setting.WaffoPancakePrivateKey = ""
	require.False(t, isWaffoPancakeWebhookEnabled())
}

func TestEpayWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	originalPayMethods := operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		operation_setting.PayMethods = originalPayMethods
	})

	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = ""
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	require.False(t, isEpayWebhookEnabled())

	operation_setting.EpayKey = "epay_key"
	require.True(t, isEpayWebhookEnabled())

	operation_setting.PayMethods = nil
	require.False(t, isEpayWebhookEnabled())
}

func setupPaymentOrders(t *testing.T) (*gorm.DB, model.User) {
	t.Helper()
	db := setupManageUserTestDB(t)
	setupOptionalClickHouseLogs(t)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}))
	old := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = old })
	user := model.User{Username: "payments", Quota: 3, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	return db, user
}

func TestPaymentFulfillment(t *testing.T) {
	db, user := setupPaymentOrders(t)
	want := user.Quota
	var logs int64
	for _, tc := range []struct {
		trade, provider, method string
		amount                  int64
		snapshot                *int
		credit                  int
	}{
		{"ref_old", "", model.PaymentMethodCreem, 500000, nil, 500000},
		{"ref_stripe", "", model.PaymentMethodStripe, 2, nil, 1750000},
		{"USR_old", "", model.PaymentMethodCreem, 2, nil, 1000000},
		{"ref_ambiguous", "", "", 500000, nil, 0},
		{"zero", model.PaymentProviderWaffo, "", 5, new(0), 0},
		{"oversized", model.PaymentProviderStripe, "", 1, new(int(common.MaxWalletQuota) + 1), 0},
		{"negative", model.PaymentProviderCreem, "", -5, nil, 0},
		{"ref_creem", model.PaymentProviderCreem, model.PaymentMethodCreem, 500000, nil, 500000},
		{"partial", model.PaymentProviderWaffo, "", 0, new(375001), 375001},
	} {
		t.Run(tc.trade, func(t *testing.T) {
			o := model.TopUp{UserId: user.Id, TradeNo: tc.trade, Amount: tc.amount, Money: 3.5, PaymentProvider: tc.provider, PaymentMethod: tc.method, Status: common.TopUpStatusPending, CreditQuota: tc.snapshot}
			require.NoError(t, o.Insert())
			err := model.ManualCompleteTopUp(o.TradeNo, "")
			if tc.credit == 0 {
				require.ErrorIs(t, err, model.ErrInvalidTopUpQuota)
				assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(tc.trade).Status)
			} else {
				require.NoError(t, err)
				require.NoError(t, model.ManualCompleteTopUp(tc.trade, ""))
				want += tc.credit
				logs++
			}
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, want, user.Quota)
			var count int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&count).Error)
			assert.Equal(t, logs, count)
		})
	}
	order := model.TopUp{UserId: user.Id, TradeNo: "creem_callback", Amount: 500000, PaymentProvider: model.PaymentProviderCreem, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	require.NoError(t, model.RechargeCreem(order.TradeNo, "", "", ""))
	require.NoError(t, model.ManualCompleteTopUp(order.TradeNo, ""))
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, want+500000, user.Quota)
}

func TestPaymentConcurrentCompletion(t *testing.T) {
	db, user := setupPaymentOrders(t)
	order := model.TopUp{UserId: user.Id, TradeNo: "parallel", Amount: 2, Money: 10, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending, CreditQuota: new(100002)}
	require.NoError(t, order.Insert())
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		conn, err := db.DB()
		require.NoError(t, err)
		conn.SetMaxOpenConns(1)
	}
	var wg sync.WaitGroup
	var manual, webhook error
	start := make(chan struct{})
	wg.Go(func() { <-start; manual = model.ManualCompleteTopUp(order.TradeNo, "") })
	wg.Go(func() { <-start; webhook = model.Recharge(order.TradeNo, "", "") })
	close(start)
	wg.Wait()
	require.NoError(t, manual)
	require.NoError(t, webhook)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 100005, user.Quota)
	var count int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestPaymentSubscriptionPurchaseLimit(t *testing.T) {
	for _, method := range []string{model.PaymentMethodStripe, model.PaymentMethodBalance} {
		t.Run(method, func(t *testing.T) {
			db, user := setupPaymentOrders(t)
			const initialQuota = 1_500_000
			require.NoError(t, db.Model(&user).Update("quota", initialQuota).Error)
			plan := model.SubscriptionPlan{Title: "限购一次", PriceAmount: 2, DurationUnit: "day", DurationValue: 1, Enabled: true, MaxPurchasePerUser: 1}
			require.NoError(t, db.Create(&plan).Error)
			model.InvalidateSubscriptionPlanCache(plan.Id)
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			const provider = model.PaymentProviderStripe
			trades := []string{"plan_first"}
			if method == model.PaymentMethodStripe {
				trades = append(trades, "plan_second")
			}
			for _, trade := range trades {
				order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, Money: 2, TradeNo: trade, PaymentProvider: provider, Status: common.TopUpStatusPending}
				require.NoError(t, order.Insert())
			}
			if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
				// SQLite 串行写入，不在持有读锁时启动另一笔写事务。
				require.NoError(t, model.CompleteSubscriptionOrder("plan_first", "", provider, ""))
			} else {
				// 精确模拟第二笔订单拿到用户锁之前，第一笔在另一个连接上提交。
				const hook = "限购套餐首笔付款提交"
				submitted := false
				require.NoError(t, db.Callback().Query().Before("gorm:query").Register(hook, func(tx *gorm.DB) {
					if tx.Statement.Table == "users" && !submitted {
						submitted = true
						tx.AddError(model.CompleteSubscriptionOrder("plan_first", "", provider, ""))
					}
				}))
				t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove(hook)) })
			}
			if method == model.PaymentMethodStripe {
				require.ErrorContains(t, model.CompleteSubscriptionOrder("plan_second", "", provider, ""), "已达到该套餐购买上限")
				assert.Equal(t, common.TopUpStatusPending, model.GetSubscriptionOrderByTradeNo("plan_second").Status)
			} else {
				require.ErrorContains(t, model.PurchaseSubscriptionWithBalance(user.Id, plan.Id), "已达到该套餐购买上限")
			}
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, initialQuota, user.Quota)
			assert.Equal(t, common.TopUpStatusSuccess, model.GetSubscriptionOrderByTradeNo("plan_first").Status)
			count, err := model.CountUserSubscriptionsByPlan(user.Id, plan.Id)
			require.NoError(t, err)
			assert.Equal(t, int64(1), count)
			var records int64
			require.NoError(t, db.Model(&model.TopUp{}).Where("user_id = ?", user.Id).Count(&records).Error)
			assert.Equal(t, int64(1), records)
		})
	}
}

func TestStripePaidWebhookRetries(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db, user := setupPaymentOrders(t)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	key, secret, price := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	t.Cleanup(func() {
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = key, secret, price
	})
	setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "local", "fixture", "price"
	order := model.TopUp{UserId: user.Id, TradeNo: stripeTradeNo("cs_wallet"), CreditQuota: new(501), Money: 1, CheckoutMoney: new(2.0), CheckoutCurrency: new("USD"), PaymentProvider: model.PaymentProviderStripe, PaymentMethod: model.PaymentMethodStripe, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	plan := model.SubscriptionPlan{Title: "测试订阅", PriceAmount: 2, DurationUnit: "day", DurationValue: 1, Enabled: true, TotalAmount: 100}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	sub := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: stripeTradeNo("cs_plan"), Money: 2, PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending}
	require.NoError(t, sub.Insert())
	const completed = "checkout.session.completed"
	const asyncPaid = "checkout.session.async_payment_succeeded"
	const failed = "checkout.session.async_payment_failed"
	const expired = "checkout.session.expired"
	deliver := func(id, kind, status string, subtotal int, valid bool) int {
		lifecycle := "complete"
		if kind == expired {
			lifecycle = "expired"
		}
		body, err := common.Marshal(gin.H{"type": kind, "data": gin.H{"object": gin.H{"id": id, "client_reference_id": order.TradeNo, "status": lifecycle, "payment_status": status, "currency": "usd", "amount_subtotal": subtotal, "amount_total": 170, "customer": "cus_local"}}})
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", bytes.NewReader(body))
		if valid {
			c.Request.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: setting.StripeWebhookSecret}).Header)
		}
		StripeWebhook(c)
		c.Writer.WriteHeaderNow()
		return rec.Code
	}
	assert.Equal(t, 400, deliver("cs_wallet", completed, "paid", 200, false))
	assert.Equal(t, 200, deliver("cs_other", completed, "paid", 200, true))
	assert.Equal(t, 200, deliver("cs_other", expired, "unpaid", 200, true))
	assert.Equal(t, 200, deliver("cs_wallet", completed, "unpaid", 200, true))
	assert.Equal(t, 503, deliver("cs_wallet", completed, "paid", 199, true))
	const hook = "测试订单查询超时"
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "subscription_orders" {
			tx.AddError(context.DeadlineExceeded)
		}
	}))
	status := deliver("cs_wallet", completed, "paid", 200, true)
	require.NoError(t, db.Callback().Query().Remove(hook))
	require.Equal(t, 503, status)
	require.NoError(t, db.Model(&user).Update("quota", common.MaxWalletQuota).Error)
	assert.Equal(t, 503, deliver("cs_wallet", completed, "paid", 200, true))
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
	require.NoError(t, db.Model(&user).Update("quota", 3).Error)
	require.Equal(t, 200, deliver("cs_wallet", completed, "paid", 200, true))
	assert.Equal(t, 200, deliver("cs_wallet", asyncPaid, "paid", 200, true))
	assert.Equal(t, 200, deliver("cs_wallet", failed, "unpaid", 200, true))
	assert.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo(order.TradeNo).Status)
	var count int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	const fail = "测试套餐开通失败"
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register(fail, func(tx *gorm.DB) {
		if tx.Statement.Table == "user_subscriptions" {
			tx.AddError(context.DeadlineExceeded)
		}
	}))
	status = deliver("cs_plan", asyncPaid, "paid", 200, true)
	require.NoError(t, db.Callback().Create().Remove(fail))
	require.Equal(t, 503, status)
	assert.Equal(t, common.TopUpStatusPending, model.GetSubscriptionOrderByTradeNo(sub.TradeNo).Status)
	for range 2 {
		require.Equal(t, 200, deliver("cs_plan", asyncPaid, "paid", 200, true))
	}
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 504, user.Quota)
	for _, tc := range []struct{ id, event, want string }{{"cs_expired", expired, common.TopUpStatusExpired}, {"cs_failed", failed, common.TopUpStatusFailed}} {
		sub.Id = 0
		sub.TradeNo = stripeTradeNo(tc.id)
		require.NoError(t, sub.Insert())
		require.Equal(t, 200, deliver(tc.id, tc.event, "unpaid", 200, true))
		assert.Equal(t, tc.want, model.GetSubscriptionOrderByTradeNo(sub.TradeNo).Status)
	}
}

func TestEpayOrderAmount(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db, user := setupPaymentOrders(t)
	addr, id, key, methods := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods = addr, id, key, methods
	})
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = "https://pay.example.com", "local", "fixture"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	order := model.TopUp{UserId: user.Id, TradeNo: "epay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, Money: 9.90, CreditQuota: new(501)}
	require.NoError(t, order.Insert())
	for _, tc := range []struct {
		paid, response string
		balance        int
	}{
		{"9.89", "fail", 3}, {"", "fail", 3}, {"9.90", "success", 504}, {"9.9", "success", 504},
	} {
		params := epay.GenerateParams(map[string]string{"out_trade_no": order.TradeNo, "money": tc.paid, "trade_status": epay.StatusTradeSuccess, "type": "alipay"}, operation_setting.EpayKey)
		query := url.Values{}
		for k, v := range params {
			query.Set(k, v)
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/epay/notify?"+query.Encode(), nil)
		EpayNotify(c)
		assert.Equal(t, tc.response, rec.Body.String())
		require.NoError(t, db.First(&user, user.Id).Error)
		assert.Equal(t, tc.balance, user.Quota)
	}
	sub := model.SubscriptionOrder{UserId: user.Id, TradeNo: "epay_sub", PaymentProvider: model.PaymentProviderEpay, Money: 9.99, Status: common.TopUpStatusPending}
	require.NoError(t, sub.Insert())
	require.ErrorContains(t, completeEpaySubscription(&epay.VerifyRes{ServiceTradeNo: sub.TradeNo, Money: "9.90"}), "金额不匹配")
	assert.Equal(t, common.TopUpStatusPending, model.GetSubscriptionOrderByTradeNo(sub.TradeNo).Status)
}

func TestCreemCheckoutProduct(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db, user := setupPaymentOrders(t)
	key, secret, products := setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts
	t.Cleanup(func() { setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts = key, secret, products })
	setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts = "local", "fixture", `[{"productId":"prod"}]`
	order := model.TopUp{UserId: user.Id, TradeNo: "ref_creem", PaymentProvider: model.PaymentProviderCreem, Status: common.TopUpStatusPending, Money: 9.99, CreditQuota: new(501), CheckoutCurrency: new("USD"), CheckoutProduct: new("prod")}
	require.NoError(t, order.Insert())
	event := CreemWebhookEvent{EventType: "checkout.completed"}
	event.Object.RequestId = order.TradeNo
	event.Object.Order.Status = "paid"
	event.Object.Order.Type = "onetime"
	event.Object.Order.Product = "prod"
	event.Object.Order.Currency = "USD"
	event.Object.Order.AmountPaid = 899
	event.Object.Customer.Name = "测试买家"
	deliver := func(product, currency string, price int) int {
		event.Object.Product.Id, event.Object.Product.Currency, event.Object.Product.Price = product, currency, price
		body, err := common.Marshal(event)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/creem/webhook", bytes.NewReader(body))
		c.Request.Header.Set(CreemSignatureHeader, generateCreemSignature(string(body), setting.CreemWebhookSecret))
		CreemWebhook(c)
		return rec.Code
	}
	assert.Equal(t, 400, deliver("other", "USD", 999))
	assert.Equal(t, 400, deliver("prod", "EUR", 999))
	assert.Equal(t, 400, deliver("prod", "USD", 899))
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
	for range 2 {
		require.Equal(t, 200, deliver("prod", "USD", 999))
	}
	plan := model.SubscriptionPlan{Title: "测试套餐", DurationUnit: "day", DurationValue: 1, Enabled: true, TotalAmount: 10}
	require.NoError(t, db.Create(&plan).Error)
	sub := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "sub_ref_creem", PaymentProvider: model.PaymentProviderCreem, Status: common.TopUpStatusPending, ProviderPayload: `{"product_id":"prod"}`}
	require.NoError(t, sub.Insert())
	event.Object.RequestId = sub.TradeNo
	assert.Equal(t, 400, deliver("other", "USD", 999))
	for range 2 {
		require.Equal(t, 200, deliver("prod", "USD", 999))
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 504, user.Quota)
	var count int64
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	assert.NotContains(t, model.GetSubscriptionOrderByTradeNo(sub.TradeNo).ProviderPayload, event.Object.Customer.Name)
}

func TestWaffoOrderNotifications(t *testing.T) {
	db, user := setupPaymentOrders(t)
	order := model.TopUp{UserId: user.Id, TradeNo: "waffo", PaymentProvider: model.PaymentProviderWaffo, Money: 123, CheckoutCurrency: new("JPY"), CreditQuota: new(501), Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	wh := core.NewWebhookHandler(&config.WaffoConfig{})
	for _, tc := range []struct{ status, currency, amount, want, response string }{
		{core.OrderStatusPayInProgress, "JPY", "123", "pending", "success"},
		{core.OrderStatusAuthorizationRequired, "JPY", "123", "pending", "success"},
		{core.OrderStatusPaySuccess, "USD", "123", "pending", "failed"},
		{core.OrderStatusPaySuccess, "JPY", "123.01", "pending", "failed"},
		{core.OrderStatusPaySuccess, "JPY", "123", "success", "success"},
		{core.OrderStatusPaySuccess, "JPY", "123", "success", "success"},
		{core.OrderStatusOrderClose, "JPY", "123", "success", "success"},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/waffo/webhook", nil)
		handleWaffoPayment(c, wh, &core.PaymentNotificationResult{MerchantOrderID: order.TradeNo, OrderStatus: tc.status, OrderCurrency: tc.currency, OrderAmount: tc.amount})
		assert.JSONEq(t, `{"message":"`+tc.response+`"}`, rec.Body.String())
		assert.Equal(t, tc.want, model.GetTopUpByTradeNo(order.TradeNo).Status)
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 504, user.Quota)
}

func TestPaymentInfoOnlyOffersAvailableMethods(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	methods, address := operation_setting.PayMethods, operation_setting.PayAddress
	key, products, webhookSecret := setting.CreemApiKey, setting.CreemProducts, setting.CreemWebhookSecret
	stripeKey, stripeSecret, price := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	display, minimum := operation_setting.GetGeneralSetting().QuotaDisplayType, setting.StripeMinTopUp
	t.Cleanup(func() {
		operation_setting.PayMethods, operation_setting.PayAddress = methods, address
		setting.CreemApiKey, setting.CreemProducts, setting.CreemWebhookSecret = key, products, webhookSecret
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = stripeKey, stripeSecret, price
		operation_setting.GetGeneralSetting().QuotaDisplayType, setting.StripeMinTopUp = display, minimum
	})
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}, {"type": "stripe", "min_topup": "9"}}
	operation_setting.PayAddress = ""
	setting.CreemApiKey, setting.CreemProducts, setting.CreemWebhookSecret = "local", `[{"productId":"prod"}]`, ""
	setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "local", "fixture", "price"
	operation_setting.GetGeneralSetting().QuotaDisplayType, setting.StripeMinTopUp = operation_setting.QuotaDisplayTypeUSD, 5
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/info", nil)
	GetTopUpInfo(c)
	var result struct {
		Data struct {
			Methods []map[string]string `json:"pay_methods"`
			Creem   bool                `json:"enable_creem_topup"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
	assert.False(t, result.Data.Creem)
	require.NotEmpty(t, result.Data.Methods)
	assert.Equal(t, "stripe", result.Data.Methods[0]["type"])
	assert.Equal(t, "9", result.Data.Methods[0]["min_topup"])
	assert.Equal(t, "alipay", operation_setting.PayMethods[0]["type"])
}

func TestEpayRSA(t *testing.T) {
	db, user := setupPaymentOrders(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	confirmPaymentComplianceForTest(t)
	original, oldMap := *operation_setting.GetPaymentSetting(), common.OptionMap
	addr, id, key, methods := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods
	t.Cleanup(func() {
		*operation_setting.GetPaymentSetting(), common.OptionMap = original, oldMap
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods = addr, id, key, methods
	})
	common.OptionMap = map[string]string{}
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = "https://pay.example.com", "local", "fixture"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	const mode = operation_setting.EpaySignTypeOptionKey
	const private = operation_setting.EpayMerchantPrivateKeyOptionKey
	const public = operation_setting.EpayPlatformPublicKeyOptionKey
	pair := func() (string, string) {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		return base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(k)), base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&k.PublicKey))
	}
	merchantPriv, merchantPub := pair()
	platformPriv, platformPub := pair()
	save := func(fields map[string]string) bool {
		payload, err := common.Marshal(OptionUpdateRequest{Key: "payment_setting.epay", Value: fields})
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(payload))
		c.Set("id", user.Id)
		c.Set("role", common.RoleRootUser)
		UpdateOption(c)
		var resp struct{ Success bool }
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.NotContains(t, rec.Body.String(), merchantPriv)
		return resp.Success
	}
	require.Error(t, model.UpdateOption(mode, "unknown"))
	require.Error(t, model.UpdateOption(mode, "RSA"))
	assert.False(t, save(map[string]string{private: merchantPriv, public: "invalid", mode: "RSA"}))
	assert.False(t, save(map[string]string{private: "invalid", public: platformPub, mode: "RSA"}))
	assert.False(t, save(map[string]string{"payment_setting.compliance_confirmed": "true"}))
	var count int64
	require.NoError(t, db.Model(&model.Option{}).Count(&count).Error)
	assert.Zero(t, count)
	require.True(t, save(map[string]string{private: merchantPriv, public: platformPub, mode: "RSA"}))
	require.Error(t, model.UpdateOption(private, ""))
	require.Error(t, model.UpdateOption(public, ""))
	var stored model.Option
	require.NoError(t, db.First(&stored, model.Option{Key: private}).Error)
	require.NotEmpty(t, stored.Value)
	assert.NotContains(t, stored.Value, merchantPriv)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	GetOptions(c)
	assert.NotContains(t, rec.Body.String(), private)
	assert.NotContains(t, rec.Body.String(), merchantPriv)
	assert.NotContains(t, rec.Body.String(), stored.Value)
	assert.Contains(t, rec.Body.String(), platformPub)
	assert.Contains(t, rec.Body.String(), mode)
	require.True(t, isEpayWebhookEnabled())
	client := GetEpayClient()
	require.NotNil(t, client)
	link, params, err := client.Purchase(&epay.PurchaseArgs{Type: "alipay", ServiceTradeNo: "rsa_order", Money: "9.90", NotifyUrl: &url.URL{Path: "/notify"}, ReturnUrl: &url.URL{Path: "/return"}})
	require.NoError(t, err)
	assert.Equal(t, "https://pay.example.com/api/pay/submit", link)
	assert.Equal(t, "RSA", params["sign_type"])
	platform, err := epay.NewClient(&epay.Config{SignType: epay.SignTypeRSA, PartnerID: "local", MerchantPrivateKey: platformPriv, PlatformPublicKey: merchantPub}, operation_setting.PayAddress)
	require.NoError(t, err)
	verified, err := platform.Verify(params)
	require.NoError(t, err)
	require.True(t, verified.VerifyStatus)
	order := model.TopUp{UserId: user.Id, TradeNo: "rsa_order", Money: 9.90, PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending, CreditQuota: new(501)}
	require.NoError(t, order.Insert())
	plan := model.SubscriptionPlan{Title: "易支付套餐", PriceAmount: 9.90, DurationUnit: "day", DurationValue: 1, Enabled: true}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	sub := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "rsa_sub", Money: 9.90, PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}
	require.NoError(t, sub.Insert())
	for _, endpoint := range []struct {
		path, trade string
		handle      gin.HandlerFunc
		redirect    bool
	}{
		{"/api/user/epay/notify", order.TradeNo, EpayNotify, false},
		{"/api/subscription/epay/notify", sub.TradeNo, SubscriptionEpayNotify, false},
		{"/api/subscription/epay/return", sub.TradeNo, SubscriptionEpayReturn, true},
	} {
		deliver := func(method string, fields map[string]string, result string) {
			t.Helper()
			query := url.Values{}
			for k, v := range fields {
				query.Set(k, v)
			}
			r := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(r)
			if method == http.MethodPost {
				ctx.Request = httptest.NewRequest(method, endpoint.path, bytes.NewBufferString(query.Encode()))
				ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			} else {
				ctx.Request = httptest.NewRequest(method, endpoint.path+"?"+query.Encode(), nil)
			}
			endpoint.handle(ctx)
			ctx.Writer.WriteHeaderNow()
			if endpoint.redirect {
				assert.Equal(t, http.StatusFound, r.Code)
				assert.Equal(t, paymentReturnPath("/wallet?pay="+result), r.Header().Get("Location"))
			} else {
				assert.Equal(t, result, r.Body.String())
			}
		}
		payload := map[string]string{"out_trade_no": endpoint.trade, "money": "9.90", "trade_status": epay.StatusTradeSuccess, "type": "alipay"}
		for _, pid := range []string{"other", "", " local"} {
			platform.Config.PartnerID = pid
			signed, err := platform.SignParams(payload)
			require.NoError(t, err)
			if pid == "" {
				delete(signed, "pid")
			}
			deliver(http.MethodGet, signed, "fail")
		}
		platform.Config.PartnerID = "local"
		deliver(http.MethodPost, epay.GenerateParams(maps.Clone(payload), operation_setting.EpayKey), "fail")
		var expired map[string]string
		synctest.Test(t, func(t *testing.T) {
			var err error
			expired, err = platform.SignParams(payload)
			require.NoError(t, err)
		})
		deliver(http.MethodGet, expired, "fail")
		signed, err := platform.SignParams(payload)
		require.NoError(t, err)
		tampered := maps.Clone(signed)
		tampered["money"] = "10.00"
		deliver(http.MethodPost, tampered, "fail")
		payload["trade_status"] = "WAIT_BUYER_PAY"
		waiting, err := platform.SignParams(payload)
		require.NoError(t, err)
		switch {
		case endpoint.redirect:
			deliver(http.MethodGet, waiting, "pending")
		case endpoint.trade == order.TradeNo:
			deliver(http.MethodPost, waiting, "success")
		default:
			deliver(http.MethodPost, waiting, "fail")
		}
		if endpoint.trade == order.TradeNo {
			assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
		} else if !endpoint.redirect {
			assert.Equal(t, common.TopUpStatusPending, model.GetSubscriptionOrderByTradeNo(sub.TradeNo).Status)
		}
		deliver(http.MethodGet, signed, "success")
		deliver(http.MethodPost, signed, "success")
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 504, user.Quota)
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	require.NoError(t, db.Migrator().DropTable(&model.Option{}))
	require.Error(t, model.UpdateOption(mode, "MD5"))
	assert.Equal(t, "RSA", operation_setting.GetPaymentSetting().EpaySignType)
	operation_setting.GetPaymentSetting().EpayMerchantPrivateKey = "invalid"
	assert.False(t, isEpayWebhookEnabled())
	operation_setting.GetPaymentSetting().EpaySignType = "unknown"
	assert.Nil(t, GetEpayClient())
}
