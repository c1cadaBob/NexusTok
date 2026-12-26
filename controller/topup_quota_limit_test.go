package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/setting"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81"
	"gorm.io/gorm"
)

func TestTopUpQuotaValidation(t *testing.T) {
	oldQuotaPerUnit := common.QuotaPerUnit
	oldDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		common.QuotaPerUnit = oldQuotaPerUnit
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplayType
	})

	testCases := []struct {
		name        string
		displayType string
		amount      int64
		wantQuota   int
		wantErr     bool
	}{
		{
			name:        "currency amount below limit",
			displayType: operation_setting.QuotaDisplayTypeUSD,
			amount:      4294,
			wantQuota:   2_147_000_000,
		},
		{
			name:        "currency amount above limit",
			displayType: operation_setting.QuotaDisplayTypeUSD,
			amount:      4295,
			wantQuota:   2_147_500_000,
		},
		{
			name:        "非整数计价单位保留全部额度",
			displayType: operation_setting.QuotaDisplayTypeTokens,
			amount:      2_147_500_001,
			wantQuota:   2_147_500_001,
		},
		{
			name:        "token amount above legacy int32 range",
			displayType: operation_setting.QuotaDisplayTypeTokens,
			amount:      4_294_500_000,
			wantQuota:   4_294_500_000,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			operation_setting.GetGeneralSetting().QuotaDisplayType = tc.displayType
			quota, err := quoteTopUp(model.PaymentProviderEpay, tc.amount, "default")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantQuota, quota.quota)
		})
	}
}

func TestValidateTopUpQuotaReturnsMaximumAmount(t *testing.T) {
	oldQuotaPerUnit := common.QuotaPerUnit
	oldDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	common.QuotaPerUnit = 500000
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	t.Cleanup(func() {
		common.QuotaPerUnit = oldQuotaPerUnit
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplayType
	})

	maxAmount := decimal.NewFromInt(common.MaxWalletQuota).
		Div(decimal.NewFromFloat(common.QuotaPerUnit)).
		Floor().IntPart()

	_, err := quoteTopUp(model.PaymentProviderEpay, maxAmount, "default")
	require.NoError(t, err)
	_, err = quoteTopUp(model.PaymentProviderEpay, maxAmount+1, "default")
	require.EqualError(t, err, fmt.Sprintf("单笔充值数量不能大于 %d", maxAmount))
}

func TestRequestAmountRejectsTopUpThatCannotBeSettled(t *testing.T) {
	oldQuotaPerUnit := common.QuotaPerUnit
	oldDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	common.QuotaPerUnit = 500000
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	t.Cleanup(func() {
		common.QuotaPerUnit = oldQuotaPerUnit
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplayType
	})

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	_, user := setupPaymentOrders(t)
	ctx.Set("id", user.Id)
	maxAmount := decimal.NewFromInt(common.MaxWalletQuota).
		Div(decimal.NewFromFloat(common.QuotaPerUnit)).
		Floor().IntPart()
	ctx.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/user/amount",
		strings.NewReader(fmt.Sprintf(`{"amount":%d}`, maxAmount+1)),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")

	RequestAmount(ctx)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, fmt.Sprintf(`{"message":"error","data":"单笔充值数量不能大于 %d"}`, maxAmount), recorder.Body.String())
}

func TestRequestAmountRejectsTopUpThatWouldOverflowWallet(t *testing.T) {
	oldQuotaPerUnit := common.QuotaPerUnit
	oldDisplayType := operation_setting.GetGeneralSetting().QuotaDisplayType
	oldDB := model.DB
	common.QuotaPerUnit = 500000
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	model.DB = db
	t.Cleanup(func() {
		common.QuotaPerUnit = oldQuotaPerUnit
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplayType
		model.DB = oldDB
		sqlDB, dbErr := db.DB()
		if dbErr == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	require.NoError(t, model.DB.Create(&model.User{
		Id:       42,
		Username: "topup_capacity_user",
		Quota:    common.MaxWalletQuota - 100_000,
		Status:   common.UserStatusEnabled,
	}).Error)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("id", 42)
	ctx.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/user/amount",
		strings.NewReader(`{"amount":1}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")

	RequestAmount(ctx)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"message":"error","data":"top-up quota limit exceeded"}`, recorder.Body.String())
}

func TestValidateCreditedQuotaRejectsOverflow(t *testing.T) {
	_, err := validateCreditedQuota(decimal.NewFromInt(int64(common.MaxWalletQuota / 2)))
	require.NoError(t, err)
	_, err = validateCreditedQuota(decimal.Zero)
	require.EqualError(t, err, "充值额度必须大于 0")
	_, err = validateCreditedQuota(decimal.NewFromInt(common.MaxWalletQuota + 1))
	require.EqualError(
		t,
		err,
		"充值额度超出系统可表示范围",
	)
}

func TestStripeCreditedQuotaIncludesGroupRatio(t *testing.T) {
	oldQuota, oldDisplay := common.QuotaPerUnit, operation_setting.GetGeneralSetting().QuotaDisplayType
	oldRatio := common.TopupGroupRatio2JSONString()
	oldPrice, oldMin := setting.StripeUnitPrice, setting.StripeMinTopUp
	oldDiscounts := operation_setting.GetPaymentSetting().AmountDiscount
	t.Cleanup(func() {
		common.QuotaPerUnit, operation_setting.GetGeneralSetting().QuotaDisplayType = oldQuota, oldDisplay
		setting.StripeUnitPrice, setting.StripeMinTopUp = oldPrice, oldMin
		operation_setting.GetPaymentSetting().AmountDiscount = oldDiscounts
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(oldRatio))
	})
	common.QuotaPerUnit, operation_setting.GetGeneralSetting().QuotaDisplayType = 500000, operation_setting.QuotaDisplayTypeUSD
	setting.StripeUnitPrice, setting.StripeMinTopUp = 1, 1
	operation_setting.GetPaymentSetting().AmountDiscount = nil
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"vip":2,"free":0,"bonus":4}`))
	for _, amount := range []int64{2147, 2148} {
		q, err := quoteTopUp(model.PaymentProviderStripe, amount, "vip")
		require.NoError(t, err)
		assert.Equal(t, int(amount)*1000000, q.quota)
	}
	q, err := quoteTopUp(model.PaymentProviderStripe, 1, "free")
	require.NoError(t, err)
	assert.Equal(t, 500000, q.quota)
	common.QuotaPerUnit = 1.5
	q, err = quoteTopUp(model.PaymentProviderStripe, 1, "vip")
	require.NoError(t, err)
	assert.Equal(t, 3, q.quota)
	common.QuotaPerUnit = 0.25
	q, err = quoteTopUp(model.PaymentProviderStripe, 1, "bonus")
	require.NoError(t, err)
	assert.Equal(t, 1, q.quota)
	_, err = quoteTopUp(model.PaymentProviderStripe, 1, "free")
	require.Error(t, err)
	common.QuotaPerUnit = common.MaxWalletQuota
	_, err = quoteTopUp(model.PaymentProviderStripe, 1, "vip")
	require.Error(t, err)
}

func TestPaymentQuoteAndSettlement(t *testing.T) {
	db, user := setupPaymentOrders(t)
	display := operation_setting.GetGeneralSetting().QuotaDisplayType
	oldPrice, oldMin := operation_setting.Price, operation_setting.MinTopUp
	oldCurrency, waffo, pancake := setting.WaffoCurrency, setting.WaffoUnitPrice, setting.WaffoPancakeUnitPrice
	oldDiscounts := operation_setting.GetPaymentSetting().AmountDiscount
	t.Cleanup(func() {
		operation_setting.GetGeneralSetting().QuotaDisplayType = display
		operation_setting.Price, operation_setting.MinTopUp = oldPrice, oldMin
		setting.WaffoCurrency, setting.WaffoUnitPrice, setting.WaffoPancakeUnitPrice = oldCurrency, waffo, pancake
		operation_setting.GetPaymentSetting().AmountDiscount = oldDiscounts
	})
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
	operation_setting.Price, operation_setting.MinTopUp = 2, 1
	setting.WaffoCurrency, setting.WaffoUnitPrice, setting.WaffoPancakeUnitPrice = " jpy ", 100, 1
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{750001: 0.8}
	for _, tc := range []struct {
		provider string
		amount   int64
		expected string
		currency string
		handler  gin.HandlerFunc
	}{
		{model.PaymentProviderEpay, 750001, "2.40", "", RequestAmount},
		{model.PaymentProviderWaffo, 127500, "26", "JPY", RequestWaffoAmount},
		{model.PaymentProviderWaffoPancake, 502500, "1.01", "USD", RequestWaffoPancakeAmount},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			common.QuotaPerUnit = 500000
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", user.Id)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"amount":%d}`, tc.amount)))
			tc.handler(c)
			var preview struct {
				Message     string `json:"message"`
				Data        string `json:"data"`
				CreditQuota int64  `json:"credit_quota"`
				Currency    string `json:"checkout_currency"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &preview))
			assert.Equal(t, "success", preview.Message)
			assert.Equal(t, tc.expected, preview.Data)
			assert.Equal(t, tc.amount, preview.CreditQuota)
			assert.Equal(t, tc.currency, preview.Currency)
			q, err := quoteTopUp(tc.provider, tc.amount, user.Group)
			require.NoError(t, err)
			o := q.pendingOrder(user.Id, tc.provider, tc.provider, tc.provider)
			require.NotNil(t, o.FractionalUnits)
			require.NoError(t, o.Insert())
			common.QuotaPerUnit = 125
			before := user.Quota
			switch tc.provider {
			case model.PaymentProviderEpay:
				_, err = model.RechargeEpay(o.TradeNo, "alipay", "")
			case model.PaymentProviderWaffo:
				err = model.RechargeWaffo(o.TradeNo, "")
			case model.PaymentProviderWaffoPancake:
				err = model.RechargeWaffoPancake(o.TradeNo)
			}
			require.NoError(t, err)
			require.NoError(t, model.ManualCompleteTopUp(o.TradeNo, ""))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.EqualValues(t, tc.amount, user.Quota-before)
		})
	}
	common.QuotaPerUnit = 500000
	_, err := quoteTopUp(model.PaymentProviderEpay, 499999, user.Group)
	require.Error(t, err)
	_, err = quoteTopUp(model.PaymentProviderWaffo, 1, user.Group)
	require.Error(t, err)
}

func TestStripeCheckoutQuote(t *testing.T) {
	oldAdaptor := stripeAdaptor
	stripeAdaptor = &StripeAdaptor{}
	t.Cleanup(func() { stripeAdaptor = oldAdaptor })
	db, user := setupPaymentOrders(t)
	oldQuota, oldDisplay := common.QuotaPerUnit, operation_setting.GetGeneralSetting().QuotaDisplayType
	oldKey, oldSecret, oldPrice := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	oldUnit, oldMin := setting.StripeUnitPrice, setting.StripeMinTopUp
	oldDiscounts := operation_setting.GetPaymentSetting().AmountDiscount
	oldRatio, oldBackend := common.TopupGroupRatio2JSONString(), stripe.GetBackend(stripe.APIBackend)
	t.Cleanup(func() {

		common.QuotaPerUnit, operation_setting.GetGeneralSetting().QuotaDisplayType = oldQuota, oldDisplay
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = oldKey, oldSecret, oldPrice
		setting.StripeUnitPrice, setting.StripeMinTopUp = oldUnit, oldMin
		operation_setting.GetPaymentSetting().AmountDiscount = oldDiscounts
		stripe.SetBackend(stripe.APIBackend, oldBackend)
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(oldRatio))
	})
	confirmPaymentComplianceForTest(t)
	setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "sk_test_fixture", "whsec_fixture", "price_local"
	common.QuotaPerUnit, setting.StripeUnitPrice, setting.StripeMinTopUp = 500000, 1, 1
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{100: 0.9, 200: 0.9, 1500000: 0.8}
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"default":1,"vip":1.5}`))
	forms := make(chan url.Values, 8)
	var sessions, yenReads atomic.Int64
	expired := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/prices/price_local":
			_, _ = io.WriteString(w, `{"id":"price_local","active":true,"type":"one_time","billing_scheme":"per_unit","currency":"usd","unit_amount":100,"product":"prod_test","tax_behavior":"exclusive"}`)
		case "GET /v1/prices/price_dinar":
			_, _ = io.WriteString(w, `{"id":"price_dinar","active":true,"type":"one_time","billing_scheme":"per_unit","currency":"kwd","unit_amount":1000,"product":"prod_test"}`)
		case "GET /v1/prices/price_restricted":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"No read permission"}}`)
		case "GET /v1/prices/price_yen":
			yenReads.Add(1)
			_, _ = io.WriteString(w, `{"id":"price_yen","active":true,"type":"one_time","billing_scheme":"per_unit","currency":"jpy","unit_amount":85,"product":"prod_test"}`)
		case "GET /v1/prices/price_fraction":
			_, _ = io.WriteString(w, `{"id":"price_fraction","active":true,"type":"one_time","billing_scheme":"per_unit","currency":"usd","unit_amount":null,"unit_amount_decimal":"0.5","product":"prod_test","tax_behavior":"exclusive"}`)
		case "POST /v1/checkout/sessions":
			if r.ParseForm() != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			forms <- r.PostForm
			quantity, _ := strconv.ParseInt(r.PostForm.Get("line_items[0][quantity]"), 10, 64)
			unit, _ := strconv.ParseInt(r.PostForm.Get("line_items[0][price_data][unit_amount]"), 10, 64)
			if r.PostForm.Get("line_items[0][price]") == "price_plan" {
				unit = 500
			}
			if r.PostForm.Get("line_items[0][price]") == "price_local" {
				unit = 100
			}
			_, _ = fmt.Fprintf(w, `{"id":"cs_test_%d","status":"open","currency":"usd","amount_subtotal":%d,"url":"https://example.invalid/pay"}`, sessions.Add(1), unit*quantity)
		default:
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/expire") {
				expired <- r.URL.Path
				_, _ = io.WriteString(w, `{"status":"expired"}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	stripe.SetBackend(stripe.APIBackend, stripe.GetBackendWithConfig(stripe.APIBackend, &stripe.BackendConfig{
		URL: stripe.String(server.URL), HTTPClient: server.Client(), MaxNetworkRetries: stripe.Int64(0),
	}))

	request := func(handler gin.HandlerFunc, amount int64) string {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("id", user.Id)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"amount":%d,"payment_method":"stripe"}`, amount)))
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		return rec.Body.String()
	}
	for _, tc := range []struct {
		name, display, group string
		price                float64
		amount               int64
		quote, inlineCents   string
		credit               int
	}{
		{"折扣", operation_setting.QuotaDisplayTypeUSD, "default", 1, 100, "90.00", "9000", 50000000},
		{"分组与折扣", operation_setting.QuotaDisplayTypeUSD, "vip", 1, 100, "135.00", "13500", 75000000},
		{"最低购买量", operation_setting.QuotaDisplayTypeTokens, "default", 1, 500000, "1.00", "", 500000},
		{"非整数单位", operation_setting.QuotaDisplayTypeTokens, "default", 1, 750000, "1.50", "150", 750000},
		{"按额度折扣", operation_setting.QuotaDisplayTypeTokens, "default", 1, 1500000, "2.40", "240", 1500000},
		{"小数单价", operation_setting.QuotaDisplayTypeUSD, "default", 0.005, 200, "0.90", "90", 100000000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			operation_setting.GetGeneralSetting().QuotaDisplayType = tc.display
			if tc.price != 1 {
				setting.StripeUnitPrice, setting.StripePriceId = tc.price, "price_fraction"
				t.Cleanup(func() { setting.StripeUnitPrice, setting.StripePriceId = 1, "price_local" })
			}
			require.NoError(t, db.Model(&user).Update("group", tc.group).Error)
			expected := gin.H{"message": "success", "data": tc.quote, "credit_quota": tc.credit}
			if tc.inlineCents != "" {
				expected["checkout_currency"] = "USD"
			}
			require.JSONEq(t, common.GetJsonString(expected), request(RequestStripeAmount, tc.amount))
			require.Contains(t, request(RequestStripePay, tc.amount), "https://example.invalid/pay")
			require.Len(t, forms, 1)
			form := <-forms
			assert.Equal(t, "1", form.Get("line_items[0][quantity]"))
			if tc.inlineCents == "" {
				assert.Equal(t, "price_local", form.Get("line_items[0][price]"))
			} else {
				assert.Empty(t, form.Get("line_items[0][price]"))
				assert.Equal(t, "prod_test", form.Get("line_items[0][price_data][product]"))
				assert.Equal(t, "usd", form.Get("line_items[0][price_data][currency]"))
				assert.Equal(t, "exclusive", form.Get("line_items[0][price_data][tax_behavior]"))
				assert.Equal(t, tc.inlineCents, form.Get("line_items[0][price_data][unit_amount]"))
			}
			var order model.TopUp
			require.NoError(t, db.Where("user_id = ?", user.Id).Last(&order).Error)
			assert.Equal(t, stripeTradeNo(fmt.Sprintf("cs_test_%d", sessions.Load())), order.TradeNo)

			common.QuotaPerUnit = 1000000
			t.Cleanup(func() { common.QuotaPerUnit = 500000 })
			require.NotNil(t, order.CreditQuota)
			assert.Equal(t, tc.credit, *order.CreditQuota)
			assert.Equal(t, tc.quote, fmt.Sprintf("%.2f", order.PaymentAmount()))
			assert.Equal(t, float64(tc.credit)/500000, order.Money)
			assert.Empty(t, form.Get("client_reference_id"))
			before := user.Quota
			require.NoError(t, model.Recharge(order.TradeNo, "cus_fixture", "127.0.0.1"))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, before+tc.credit, user.Quota)
		})
	}

	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
	assert.Contains(t, request(RequestStripeAmount, 5000000000), `"10000.00"`)
	for _, handler := range []gin.HandlerFunc{RequestStripeAmount, RequestStripePay} {
		assert.Contains(t, request(handler, 499999), "不能小于 500000")
		assert.Contains(t, request(handler, 5000000001), "不能大于 10000 个计价单位")
	}

	for _, disabled := range []string{"webhook", "terms"} {
		t.Run(disabled, func(t *testing.T) {
			if disabled == "webhook" {
				setting.StripeWebhookSecret = ""
				t.Cleanup(func() { setting.StripeWebhookSecret = "whsec_fixture" })
			} else {
				operation_setting.GetPaymentSetting().ComplianceConfirmed = false
				t.Cleanup(func() { operation_setting.GetPaymentSetting().ComplianceConfirmed = true })
			}
			before := sessions.Load()
			for _, handler := range []gin.HandlerFunc{RequestStripeAmount, RequestStripePay} {
				assert.Contains(t, request(handler, 750000), "Stripe 支付未启用")
			}
			assert.Equal(t, before, sessions.Load())
		})
	}

	setting.StripePriceId = "price_dinar"
	q, err := quoteTopUp(model.PaymentProviderStripe, 750000, "default")
	require.NoError(t, err)
	item, err := q.lineItem(t.Context())
	require.NoError(t, err)
	require.NotNil(t, item.PriceData)
	assert.Equal(t, stripe.Int64(1500), item.PriceData.UnitAmount)

	setting.StripeUnitPrice, setting.StripePriceId = 1.50, "price_restricted"
	require.JSONEq(t, `{"message":"success","data":"1.50","credit_quota":500000}`, request(RequestStripeAmount, 500000))
	assert.Contains(t, request(RequestStripeAmount, 750000), "无法读取 Stripe 价格")
	setting.StripeUnitPrice = 2
	assert.Contains(t, request(RequestStripeAmount, 750000), "无法读取 Stripe 价格")

	setting.StripeUnitPrice, setting.StripePriceId = 85, "price_yen"
	for _, tokens := range []int64{750000, 1250000} {
		assert.Contains(t, request(RequestStripeAmount, tokens), "充值金额不符合币种精度")
	}
	assert.Equal(t, int64(1), yenReads.Load())
	assert.Contains(t, request(RequestStripePay, 750000), "拉起支付失败")
	require.JSONEq(t, `{"message":"success","data":"85.00","credit_quota":500000}`, request(RequestStripeAmount, 500000))
	setting.StripeUnitPrice, setting.StripePriceId = 1, "price_local"
	require.JSONEq(t, `{"message":"success","data":"1.50","credit_quota":750000,"checkout_currency":"USD"}`, request(RequestStripeAmount, 750000))

	setting.StripeUnitPrice = 2
	assert.Contains(t, request(RequestStripePay, 750000), "拉起支付失败")
	assert.Contains(t, request(RequestStripePay, 500000), "拉起支付失败")
	require.Len(t, expired, 1)
	assert.Equal(t, fmt.Sprintf("/v1/checkout/sessions/cs_test_%d/expire", sessions.Load()), <-expired)
	require.Len(t, forms, 1)
	<-forms

	setting.StripeUnitPrice = 1
	require.NoError(t, db.Model(&user).Updates(map[string]any{"group": "vip", "quota": common.MaxWalletQuota - 600000}).Error)
	for _, handler := range []gin.HandlerFunc{RequestStripeAmount, RequestStripePay} {
		assert.Contains(t, request(handler, 500000), "top-up quota limit exceeded")
	}
	var count int64
	require.NoError(t, db.Model(&model.TopUp{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Equal(t, int64(6), count)
	plan := model.SubscriptionPlan{Title: "套餐", Enabled: true, PriceAmount: 5, StripePriceId: "price_plan", DurationUnit: "day", DurationValue: 1}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Set("id", user.Id)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/stripe/pay", strings.NewReader(fmt.Sprintf(`{"plan_id":%d}`, plan.Id)))
	SubscriptionRequestStripePay(ctx)
	require.Contains(t, rec.Body.String(), "https://example.invalid/pay")
	require.NotEmpty(t, forms)
	form := <-forms
	assert.Equal(t, "subscription", form.Get("mode"))
	assert.Empty(t, form.Get("client_reference_id"))
	assert.Empty(t, form.Get("customer_creation"))
	assert.Equal(t, "price_plan", form.Get("line_items[0][price]"))
	sub := model.GetSubscriptionOrderByTradeNo(stripeTradeNo(fmt.Sprintf("cs_test_%d", sessions.Load())))
	require.NotNil(t, sub)
	assert.Equal(t, plan.Id, sub.PlanId)
	assert.Equal(t, user.Id, sub.UserId)
}

func TestStripeMinorAmount(t *testing.T) {
	for _, tc := range []struct {
		currency stripe.Currency
		amount   string
		want     int64
	}{
		{"usd", "1.50", 150},
		{"kwd", "1.00", 1000},
		{"bhd", "1.23", 1230},
		{"jod", "1.23", 1230},
		{"omr", "1.23", 1230},
		{"tnd", "1.23", 1230},
		{"jpy", "150", 150},
		{"jpy", "1.50", 0},
		{"ugx", "150", 15000},
		{"isk", "1.50", 0},
		{"usd", "92233720368547758.08", 0},
	} {
		amount, err := decimal.NewFromString(tc.amount)
		require.NoError(t, err)
		minor, err := stripeMinorAmount(amount, tc.currency)
		if tc.want == 0 {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		assert.Equal(t, tc.want, minor)
	}
}
