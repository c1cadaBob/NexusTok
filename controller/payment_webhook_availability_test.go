package controller

import (
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
	"sync"
	"testing"

	"github.com/c1cadaBob/NexusTok/setting"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"
	"github.com/stretchr/testify/require"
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
