package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/checkout/session"
	"github.com/stripe/stripe-go/v81/price"
	"github.com/stripe/stripe-go/v81/webhook"
)

var stripeAdaptor = &StripeAdaptor{}

// StripePayRequest represents a payment request for Stripe checkout.
type StripePayRequest struct {
	// Amount is the quantity of units to purchase.
	Amount int64 `json:"amount"`
	// PaymentMethod specifies the payment method (e.g., "stripe").
	PaymentMethod string `json:"payment_method"`
	// SuccessURL is the optional custom URL to redirect after successful payment.
	// If empty, defaults to the server's console log page.
	SuccessURL string `json:"success_url,omitempty"`
	// CancelURL is the optional custom URL to redirect when payment is canceled.
	// If empty, defaults to the server's console topup page.
	CancelURL string `json:"cancel_url,omitempty"`
}

type StripeAdaptor struct {
	currencyMu sync.Mutex
	priceID    string
	currency   stripe.Currency
	retryAfter time.Time
}

// 预览复用当前价格的固定币种，结账时仍单独校验实际小计。
func (a *StripeAdaptor) previewCurrency(ctx context.Context) stripe.Currency {
	a.currencyMu.Lock()
	defer a.currencyMu.Unlock()
	id := setting.StripePriceId
	if id == a.priceID && (a.currency != "" || time.Now().Before(a.retryAfter)) {
		return a.currency
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	p, err := stripeTopUpPrice(ctx, id)
	a.priceID = id
	if err != nil || p == nil || p.Currency == "" {
		a.currency = ""
		a.retryAfter = time.Now().Add(10 * time.Second)
		return ""
	}
	a.currency = p.Currency
	return a.currency
}

func (a *StripeAdaptor) RequestAmount(c *gin.Context, req *StripePayRequest) {
	if !isStripeTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Stripe 支付未启用"})
		return
	}
	q, user := checkedTopUpQuote(c, model.PaymentProviderStripe, req.Amount)
	if user == nil {
		return
	}
	direct := q.usesConfiguredPrice()
	if !direct || !q.total.IsInteger() {
		currency := a.previewCurrency(c.Request.Context())
		if currency == "" && !direct {
			c.JSON(http.StatusOK, gin.H{"message": "error", "data": "无法读取 Stripe 价格"})
			return
		}
		if currency != "" {
			if _, err := stripeMinorAmount(q.total, currency); err != nil {
				c.JSON(http.StatusOK, gin.H{"message": "error", "data": "充值金额不符合币种精度"})
				return
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": q.total.StringFixed(2)})
}

func (*StripeAdaptor) RequestPay(c *gin.Context, req *StripePayRequest) {
	if req.PaymentMethod != model.PaymentMethodStripe || !isStripeTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "Stripe 支付未启用"})
		return
	}
	if req.SuccessURL != "" && common.ValidateRedirectURL(req.SuccessURL) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "支付成功重定向URL不在可信任域名列表中", "data": ""})
		return
	}

	if req.CancelURL != "" && common.ValidateRedirectURL(req.CancelURL) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "支付取消重定向URL不在可信任域名列表中", "data": ""})
		return
	}

	q, user := checkedTopUpQuote(c, model.PaymentProviderStripe, req.Amount)
	if user == nil {
		return
	}
	checkout, err := createStripeTopUpSession(c.Request.Context(), user.StripeCustomer, user.Email, q, req.SuccessURL, req.CancelURL)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Stripe 创建充值会话失败，用户 %d，错误类型 %T", user.Id, err))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起支付失败"})
		return
	}
	q.currency = strings.ToUpper(string(checkout.Currency))
	order := q.pendingOrder(user.Id, stripeTradeNo(checkout.ID), model.PaymentProviderStripe, model.PaymentMethodStripe)
	if err := order.Insert(); err != nil {
		expireStripeCheckout(c.Request.Context(), checkout)
		logger.LogError(c.Request.Context(), fmt.Sprintf("Stripe 保存充值订单失败，订单号 %s", order.TradeNo))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"pay_link": checkout.URL}})
}

func RequestStripeAmount(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	stripeAdaptor.RequestAmount(c, &req)
}

func RequestStripePay(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	stripeAdaptor.RequestPay(c, &req)
}

func StripeWebhook(c *gin.Context) {
	ctx := c.Request.Context()
	if !isStripeWebhookEnabled() {
		logger.LogWarn(ctx, fmt.Sprintf("Stripe webhook 被拒绝 reason=webhook_disabled path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		c.AbortWithStatus(http.StatusForbidden)
		return
	}

	payload, err := io.ReadAll(c.Request.Body)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("Stripe webhook 读取请求体失败 path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}

	signature := c.GetHeader("Stripe-Signature")
	event, err := webhook.ConstructEventWithOptions(payload, signature, setting.StripeWebhookSecret, webhook.ConstructEventOptions{
		IgnoreAPIVersionMismatch: true,
	})

	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("Stripe webhook 验签失败 path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted, stripe.EventTypeCheckoutSessionExpired, stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded, stripe.EventTypeCheckoutSessionAsyncPaymentFailed:
	default:
		c.Status(http.StatusOK)
		return
	}
	var checkout stripe.CheckoutSession
	if event.Data == nil || common.Unmarshal(event.Data.Raw, &checkout) != nil || checkout.ID == "" {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	// 仅接受服务端创建的会话标识，不使用付款方提供的关联值定位旧订单。
	trade := stripeTradeNo(checkout.ID)
	LockOrder(trade)
	defer UnlockOrder(trade)
	err = applyStripeCheckout(trade, event.Type, &checkout, c.ClientIP())
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("Stripe 订单处理异常，订单号 %s，事件 %s，原因 %v", trade, event.Type, err))
		if !errors.Is(err, model.ErrTopUpNotFound) && !errors.Is(err, model.ErrPaymentMethodMismatch) && !errors.Is(err, model.ErrTopUpStatusInvalid) && !errors.Is(err, model.ErrSubscriptionOrderStatusInvalid) {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
	}
	c.Status(http.StatusOK)
}

func applyStripeCheckout(trade string, event stripe.EventType, checkout *stripe.CheckoutSession, ip string) error {
	const provider = model.PaymentProviderStripe
	if event == stripe.EventTypeCheckoutSessionExpired || event == stripe.EventTypeCheckoutSessionAsyncPaymentFailed {
		target := common.TopUpStatusFailed
		if event == stripe.EventTypeCheckoutSessionExpired {
			if checkout.Status != stripe.CheckoutSessionStatusExpired {
				return nil
			}
			target = common.TopUpStatusExpired
		}
		if checkout.PaymentStatus == stripe.CheckoutSessionPaymentStatusPaid {
			return nil
		}
		err := model.CloseSubscriptionOrder(trade, provider, target)
		if errors.Is(err, model.ErrSubscriptionOrderNotFound) {
			return model.UpdatePendingTopUpStatus(trade, provider, target)
		}
		return err
	}
	if checkout.Status != stripe.CheckoutSessionStatusComplete || checkout.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		return nil
	}
	customer := ""
	if checkout.Customer != nil {
		customer = checkout.Customer.ID
	}
	details := common.GetJsonString(gin.H{"customer": customer, "amount_total": checkout.AmountTotal, "currency": checkout.Currency, "event_type": event})
	// 只有确实不存在订阅订单时才能继续查钱包，查询异常留给支付方重投。
	err := model.CompleteSubscriptionOrder(trade, details, provider, "")
	if !errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		return err
	}
	order, err := model.FindTopUpByTradeNo(trade)
	if err != nil {
		return err
	}
	if order == nil {
		return model.ErrTopUpNotFound
	}
	if order.PaymentProvider != provider {
		return model.ErrPaymentMethodMismatch
	}
	if order.Status == common.TopUpStatusSuccess {
		return nil
	}
	if order.CheckoutMoney != nil {
		expected, err := stripeMinorAmount(decimal.NewFromFloat(*order.CheckoutMoney), checkout.Currency)
		if err != nil || order.CheckoutCurrency == nil || !strings.EqualFold(*order.CheckoutCurrency, string(checkout.Currency)) || expected != checkout.AmountSubtotal {
			return errors.New("Stripe 结账币种或折扣税费前小计不一致，待核对")
		}
	}
	return model.Recharge(trade, customer, ip)
}

// 会话摘要作为本地订单号，钱包历史中不暴露完整会话标识。
func stripeTradeNo(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	return fmt.Sprintf("stripe_%x", common.Sha256Raw([]byte(sessionID))[:16])
}

// Stripe 三位小数币种以千分之一为单位，零小数币种必须整额。
func stripeMinorUnits(amount decimal.Decimal, currency stripe.Currency) decimal.Decimal {
	switch currency {
	case "bhd", "jod", "kwd", "omr", "tnd":
		return amount.Shift(3)
	case "bif", "clp", "djf", "gnf", "jpy", "kmf", "krw", "mga", "pyg", "rwf", "vnd", "vuv", "xaf", "xof", "xpf":
		return amount
	default:
		return amount.Shift(2)
	}
}

func stripeMinorAmount(amount decimal.Decimal, currency stripe.Currency) (int64, error) {
	if currency == "" {
		return 0, errors.New("缺少 Stripe 币种")
	}

	// ISK 和 UGX 即使整额仍要求末两位为零。
	if (currency == "isk" || currency == "ugx") && !amount.IsInteger() {
		return 0, errors.New("Stripe 币种必须按整数支付")
	}
	amount = stripeMinorUnits(amount, currency)
	if !amount.IsPositive() || !amount.IsInteger() || amount.GreaterThan(decimal.NewFromInt(math.MaxInt64)) {
		return 0, errors.New("金额不符合 Stripe 币种精度")
	}
	return amount.IntPart(), nil
}

func stripeTopUpPrice(ctx context.Context, id string) (*stripe.Price, error) {
	key := setting.StripeApiSecret
	if id == "" || (!strings.HasPrefix(key, "sk_") && !strings.HasPrefix(key, "rk_")) {
		return nil, errors.New("Stripe 价格配置无效")
	}
	client := price.Client{B: stripe.GetBackend(stripe.APIBackend), Key: key}
	params := &stripe.PriceParams{}
	params.Context = ctx
	return client.Get(id, params)
}

func (q topUpQuote) usesConfiguredPrice() bool {
	return q.units.IsInteger() && q.unitPrice.Mul(q.units).Equal(q.total)
}

func (q topUpQuote) lineItem(ctx context.Context) (*stripe.CheckoutSessionLineItemParams, error) {
	priceID := setting.StripePriceId

	if q.usesConfiguredPrice() {
		return &stripe.CheckoutSessionLineItemParams{Price: stripe.String(priceID), Quantity: stripe.Int64(q.units.IntPart())}, nil
	}

	p, err := stripeTopUpPrice(ctx, priceID)
	if err != nil {
		return nil, err
	}
	if p == nil || !p.Active || p.Type != stripe.PriceTypeOneTime || p.BillingScheme != stripe.PriceBillingSchemePerUnit ||
		p.CustomUnitAmount != nil || p.TransformQuantity != nil || p.Product == nil || p.Product.ID == "" {
		return nil, errors.New("Stripe 充值必须使用有效的单次单价")
	}
	unit := decimal.NewFromInt(p.UnitAmount)
	if p.UnitAmountDecimal > 0 && !math.IsInf(p.UnitAmountDecimal, 0) {
		unit = decimal.NewFromFloat(p.UnitAmountDecimal)
	}
	if !stripeMinorUnits(q.unitPrice, p.Currency).Equal(unit) {
		return nil, errors.New("Stripe 单价与系统配置不符")
	}
	total, err := stripeMinorAmount(q.total, p.Currency)
	if err != nil {
		return nil, err
	}
	data := &stripe.CheckoutSessionLineItemPriceDataParams{
		Currency:   stripe.String(string(p.Currency)),
		Product:    stripe.String(p.Product.ID),
		UnitAmount: stripe.Int64(total),
	}
	if p.TaxBehavior == stripe.PriceTaxBehaviorExclusive || p.TaxBehavior == stripe.PriceTaxBehaviorInclusive {
		data.TaxBehavior = stripe.String(string(p.TaxBehavior))
	}
	return &stripe.CheckoutSessionLineItemParams{PriceData: data, Quantity: stripe.Int64(1)}, nil
}

func createStripeTopUpSession(ctx context.Context, customerId, email string, quote topUpQuote, successURL, cancelURL string) (*stripe.CheckoutSession, error) {
	if !strings.HasPrefix(setting.StripeApiSecret, "sk_") && !strings.HasPrefix(setting.StripeApiSecret, "rk_") {
		return nil, errors.New("Stripe 配置无效")
	}
	item, err := quote.lineItem(ctx)
	if err != nil {
		return nil, err
	}

	if successURL == "" {
		successURL = paymentReturnPath("/usage-logs")
	}
	if cancelURL == "" {
		cancelURL = paymentReturnPath("/wallet")
	}

	params := &stripe.CheckoutSessionParams{
		SuccessURL:          stripe.String(successURL),
		CancelURL:           stripe.String(cancelURL),
		LineItems:           []*stripe.CheckoutSessionLineItemParams{item},
		Mode:                stripe.String(string(stripe.CheckoutSessionModePayment)),
		AllowPromotionCodes: stripe.Bool(setting.StripePromotionCodesEnabled),
	}

	params.Context = ctx
	checkout, err := createStripeCheckoutSession(params, customerId, email)
	if err != nil {
		return nil, err
	}

	expected, err := stripeMinorAmount(quote.total, checkout.Currency)
	if err != nil || checkout.AmountSubtotal != expected {
		expireStripeCheckout(ctx, checkout)
		return nil, errors.New("Stripe 结账小计与报价不一致")
	}
	return checkout, nil
}

func createStripeCheckoutSession(params *stripe.CheckoutSessionParams, customerId, email string) (*stripe.CheckoutSession, error) {
	if customerId == "" {
		if email != "" {
			params.CustomerEmail = stripe.String(email)
		}

		if stripe.StringValue(params.Mode) == string(stripe.CheckoutSessionModePayment) {
			params.CustomerCreation = stripe.String(string(stripe.CheckoutSessionCustomerCreationAlways))
		}
	} else {
		params.Customer = stripe.String(customerId)
	}

	client := session.Client{B: stripe.GetBackend(stripe.APIBackend), Key: setting.StripeApiSecret}
	checkout, err := client.New(params)
	if err != nil {
		return nil, err
	}
	if checkout.ID == "" || checkout.URL == "" {
		return nil, errors.New("Stripe 返回的结账会话不完整")
	}
	return checkout, nil
}

func expireStripeCheckout(ctx context.Context, checkout *stripe.CheckoutSession) {
	if checkout.Status != stripe.CheckoutSessionStatusOpen {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	client := session.Client{B: stripe.GetBackend(stripe.APIBackend), Key: setting.StripeApiSecret}
	params := &stripe.CheckoutSessionExpireParams{}
	params.Context = ctx
	if _, err := client.Expire(checkout.ID, params); err != nil {
		logger.LogWarn(ctx, "Stripe 关闭未使用的结账会话失败，订单号 "+stripeTradeNo(checkout.ID))
	}
}
