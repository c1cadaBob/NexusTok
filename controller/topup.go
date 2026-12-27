package controller

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

func GetTopUpInfo(c *gin.Context) {
	complianceConfirmed := operation_setting.IsPaymentComplianceConfirmed()

	// 获取支付方式
	payMethods := slices.Clone(operation_setting.PayMethods)
	stripeMin := minimumTopUp(setting.StripeMinTopUp)
	// 仅列出当前允许下单的方式，避免未配置的渠道成为默认报价来源。
	payMethods = slices.DeleteFunc(payMethods, func(method map[string]string) bool {
		switch method["type"] {
		case model.PaymentMethodStripe:
			return !isStripeTopUpEnabled()
		case model.PaymentMethodWaffo:
			return !isWaffoTopUpEnabled()
		case model.PaymentMethodWaffoPancake:
			return !isWaffoPancakeTopUpEnabled()
		default:
			return !isEpayTopUpEnabled()
		}
	})

	// 如果启用了 Stripe 支付，添加到支付方法列表
	if isStripeTopUpEnabled() {
		// 检查是否已经包含 Stripe
		hasStripe := false
		for i, method := range payMethods {
			if method["type"] == "stripe" {
				if n, err := strconv.ParseInt(method["min_topup"], 10, 64); err != nil || n < stripeMin {
					payMethods[i] = maps.Clone(method)
					payMethods[i]["min_topup"] = strconv.FormatInt(stripeMin, 10)
				}
				hasStripe = true
				break
			}
		}

		if !hasStripe {
			stripeMethod := map[string]string{
				"name":      "Stripe",
				"type":      "stripe",
				"color":     "#635BFF",
				"min_topup": strconv.FormatInt(stripeMin, 10),
			}
			payMethods = append(payMethods, stripeMethod)
		}
	}

	// Waffo Pancake is displayed above the standard Waffo gateway.
	enableWaffoPancake := isWaffoPancakeTopUpEnabled()
	if enableWaffoPancake {
		hasWaffoPancake := false
		for _, method := range payMethods {
			if method["type"] == model.PaymentMethodWaffoPancake {
				hasWaffoPancake = true
				break
			}
		}

		if !hasWaffoPancake {
			payMethods = append(payMethods, map[string]string{
				"name":      "Waffo Pancake",
				"type":      model.PaymentMethodWaffoPancake,
				"color":     "#F97316",
				"min_topup": strconv.Itoa(setting.WaffoPancakeMinTopUp),
			})
		}
	}

	// 如果启用了 Waffo 支付，添加到支付方法列表
	enableWaffo := isWaffoTopUpEnabled()
	if enableWaffo {
		hasWaffo := false
		for _, method := range payMethods {
			if method["type"] == model.PaymentMethodWaffo {
				hasWaffo = true
				break
			}
		}

		if !hasWaffo {
			waffoMethod := map[string]string{
				"name":      "Waffo (Global Payment)",
				"type":      model.PaymentMethodWaffo,
				"color":     "#3B82F6",
				"min_topup": strconv.Itoa(setting.WaffoMinTopUp),
			}
			payMethods = append(payMethods, waffoMethod)
		}
	}

	data := gin.H{
		"enable_online_topup":              isEpayTopUpEnabled(),
		"enable_stripe_topup":              isStripeTopUpEnabled(),
		"enable_creem_topup":               isCreemWebhookEnabled(),
		"enable_waffo_topup":               enableWaffo,
		"enable_waffo_pancake_topup":       enableWaffoPancake,
		"enable_redemption":                complianceConfirmed,
		"payment_compliance_confirmed":     complianceConfirmed,
		"payment_compliance_terms_version": operation_setting.CurrentComplianceTermsVersion,
		"waffo_pay_methods": func() any {
			if enableWaffo {
				return setting.GetWaffoPayMethods()
			}
			return nil
		}(),
		"creem_products":          setting.CreemProducts,
		"pay_methods":             payMethods,
		"min_topup":               minimumTopUp(operation_setting.MinTopUp),
		"stripe_min_topup":        stripeMin,
		"waffo_min_topup":         setting.WaffoMinTopUp,
		"waffo_pancake_min_topup": setting.WaffoPancakeMinTopUp,
		"amount_options":          operation_setting.GetPaymentSetting().AmountOptions,
		"discount":                operation_setting.GetPaymentSetting().AmountDiscount,
		"topup_link":              common.TopUpLink,
	}
	common.ApiSuccess(c, data)
}

type EpayRequest struct {
	Amount        int64  `json:"amount"`
	PaymentMethod string `json:"payment_method"`
}

type AmountRequest struct {
	Amount int64 `json:"amount"`
}

func GetEpayClient() *epay.Client {
	if operation_setting.PayAddress == "" || operation_setting.EpayId == "" || operation_setting.EpayKey == "" {
		return nil
	}
	withUrl, err := epay.NewClient(&epay.Config{
		PartnerID: operation_setting.EpayId,
		Key:       operation_setting.EpayKey,
	}, operation_setting.PayAddress)
	if err != nil {
		return nil
	}
	return withUrl
}

// 下单、金额预览和入账共享同一份购买量与报价。金额仅在发送给网关时按币种舍入一次。
type topUpQuote struct {
	units, unitPrice, total, creditUnits decimal.Decimal
	quota                                int
	currency                             string
	precision                            int32
}

func minimumTopUp(minimum int) int64 {
	if operation_setting.GetQuotaDisplayType() != operation_setting.QuotaDisplayTypeTokens {
		return int64(minimum)
	}
	if !(common.QuotaPerUnit > 0) || math.IsInf(common.QuotaPerUnit, 0) {
		return common.MaxWalletQuota
	}
	n, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(minimum)).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Ceil())
	if err != nil {
		return common.MaxWalletQuota
	}
	return int64(n)
}

func quoteTopUp(provider string, amount int64, group string) (topUpQuote, error) {
	var q topUpQuote
	if !(common.QuotaPerUnit > 0) || math.IsInf(common.QuotaPerUnit, 0) || amount <= 0 {
		return q, errors.New("充值数量无效")
	}
	rate := decimal.NewFromFloat(common.QuotaPerUnit)
	q.units = decimal.NewFromInt(amount)
	credit := q.units.Mul(rate)
	tokens := operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens
	if tokens {
		credit = q.units
		q.units = credit.DivRound(rate, 32)
	}
	q.precision = 2
	var minimum int64
	var price float64
	switch provider {
	case model.PaymentProviderEpay:
		minimum, price = minimumTopUp(operation_setting.MinTopUp), operation_setting.Price
	case model.PaymentProviderWaffo:
		minimum, price = int64(setting.WaffoMinTopUp), setting.WaffoUnitPrice
		q.currency = getWaffoCurrency()
		if zeroDecimalCurrencies[q.currency] {
			q.precision = 0
		}
	case model.PaymentProviderWaffoPancake:
		minimum, price = int64(setting.WaffoPancakeMinTopUp), setting.WaffoPancakeUnitPrice
		q.currency = "USD"
	case model.PaymentProviderStripe:
		minimum, price = minimumTopUp(setting.StripeMinTopUp), setting.StripeUnitPrice
		if q.units.GreaterThan(decimal.NewFromInt(10000)) {
			return q, errors.New("充值数量不能大于 10000 个计价单位")
		}
	default:
		return q, errors.New("不支持的支付渠道")
	}
	if amount < minimum {
		return q, fmt.Errorf("充值数量不能小于 %d", minimum)
	}
	ratio := common.GetTopupGroupRatio(group)
	if ratio == 0 {
		ratio = 1
	}
	discount := operation_setting.GetPaymentSetting().AmountDiscount[int(amount)]
	if discount <= 0 {
		discount = 1
	}
	for _, v := range []float64{price, ratio, discount} {
		if !(v > 0) || math.IsInf(v, 0) {
			return q, errors.New("充值价格配置无效")
		}
	}
	q.unitPrice = decimal.NewFromFloat(price)
	multiplier := decimal.NewFromFloat(ratio)
	q.creditUnits = q.units
	if provider == model.PaymentProviderStripe {
		credit = credit.Mul(multiplier)
		q.creditUnits = q.units.Mul(multiplier)
	}
	quota, err := validateCreditedQuota(credit)
	if err != nil {
		if !tokens && provider != model.PaymentProviderStripe && credit.GreaterThan(decimal.NewFromInt(common.MaxWalletQuota)) {
			return q, fmt.Errorf("单笔充值数量不能大于 %s", decimal.NewFromInt(common.MaxWalletQuota).Div(rate).Floor().String())
		}
		return q, err
	}
	q.quota = quota
	total := q.units.Mul(q.unitPrice).Mul(multiplier).Mul(decimal.NewFromFloat(discount))
	q.total = total.Round(q.precision)
	// 浮点金额写回数据库后必须仍能还原为原来的币种金额。
	money := q.total.InexactFloat64()
	if math.IsInf(money, 0) || !decimal.NewFromFloat(money).Equal(q.total) {
		return q, errors.New("充值金额超出可表示范围")
	}
	if total.LessThan(decimal.New(1, -2)) || !q.total.IsPositive() || (provider == model.PaymentProviderStripe && q.total.Equal(decimal.New(1, -2))) {
		return q, errors.New("充值金额过低")
	}
	return q, nil
}

func (q topUpQuote) pendingOrder(userID int, trade, provider, method string) *model.TopUp {
	o := &model.TopUp{UserId: userID, TradeNo: trade, PaymentProvider: provider, PaymentMethod: method, Money: q.total.InexactFloat64(), CreditQuota: &q.quota, CreateTime: time.Now().Unix(), Status: common.TopUpStatusPending}
	if q.units.IsInteger() && q.units.LessThanOrEqual(decimal.NewFromInt(math.MaxInt64)) {
		o.Amount = q.units.IntPart()
	} else {
		// 旧节点不支持小数单位，保留零值以免其按截断数量发放。
		o.FractionalUnits = new(q.units.InexactFloat64())
	}
	if q.currency != "" {
		o.CheckoutCurrency = &q.currency
	}
	if provider == model.PaymentProviderStripe {
		o.CheckoutMoney = new(o.Money)
		o.Money = q.creditUnits.InexactFloat64()
	}
	return o
}

func checkedTopUpQuote(c *gin.Context, provider string, amount int64) (topUpQuote, *model.User) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "用户不存在"})
		return topUpQuote{}, nil
	}
	q, err := quoteTopUp(provider, amount, user.Group)
	if err == nil {
		err = model.ValidateTopUpQuotaCapacity(id, q.quota)
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": common.PublicError(err).Error()})
		return topUpQuote{}, nil
	}
	return q, user
}

func previewTopUp(c *gin.Context, provider string) {
	var req AmountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	q, user := checkedTopUpQuote(c, provider, req.Amount)
	if user == nil {
		return
	}
	q.writePreview(c)
}

// 保留原有字符串金额，附带预计到账的整数额度和已知的结账币种。
func (q topUpQuote) writePreview(c *gin.Context) {
	result := gin.H{"message": "success", "data": q.total.StringFixed(q.precision), "credit_quota": q.quota}
	if q.currency != "" {
		result["checkout_currency"] = q.currency
	}
	c.JSON(http.StatusOK, result)
}

func validateCreditedQuota(quota decimal.Decimal) (int, error) {
	value, err := common.WalletQuotaFromDecimalStrict(quota)
	if err != nil {
		return 0, errors.New("充值额度超出系统可表示范围")
	}
	if value <= 0 {
		return 0, errors.New("充值额度必须大于 0")
	}
	return value, nil
}

func RequestEpay(c *gin.Context) {
	var req EpayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	if !isEpayTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "易支付未启用"})
		return
	}
	q, user := checkedTopUpQuote(c, model.PaymentProviderEpay, req.Amount)
	if user == nil {
		return
	}
	id := user.Id
	if !operation_setting.ContainsPayMethod(req.PaymentMethod) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "支付方式不存在"})
		return
	}

	callBackAddress := service.GetCallbackAddress()
	returnUrl, _ := url.Parse(paymentReturnPath("/usage-logs"))
	notifyUrl, _ := url.Parse(callBackAddress + "/api/user/epay/notify")
	tradeNo := fmt.Sprintf("%s%d", common.GetRandomString(6), time.Now().Unix())
	tradeNo = fmt.Sprintf("USR%dNO%s", id, tradeNo)
	client := GetEpayClient()
	if client == nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "当前管理员未配置支付信息"})
		return
	}
	uri, params, err := client.Purchase(&epay.PurchaseArgs{
		Type:           req.PaymentMethod,
		ServiceTradeNo: tradeNo,
		Name:           fmt.Sprintf("TUC%d", req.Amount),
		Money:          q.total.StringFixed(q.precision),
		Device:         epay.PC,
		NotifyUrl:      notifyUrl,
		ReturnUrl:      returnUrl,
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 拉起支付失败 user_id=%d trade_no=%s payment_method=%s amount=%d error=%q", id, tradeNo, req.PaymentMethod, req.Amount, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起支付失败"})
		return
	}
	topUp := q.pendingOrder(id, tradeNo, model.PaymentProviderEpay, req.PaymentMethod)
	err = topUp.Insert()
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 创建充值订单失败 user_id=%d trade_no=%s payment_method=%s amount=%d error=%q", id, tradeNo, req.PaymentMethod, req.Amount, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 充值订单创建成功 user_id=%d trade_no=%s payment_method=%s amount=%d money=%.2f", id, tradeNo, req.PaymentMethod, req.Amount, topUp.Money))
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": params, "url": uri})
}

// tradeNo lock
var orderLocks sync.Map
var createLock sync.Mutex

// refCountedMutex 带引用计数的互斥锁，确保最后一个使用者才从 map 中删除
type refCountedMutex struct {
	mu       sync.Mutex
	refCount int
}

// LockOrder 尝试对给定订单号加锁
func LockOrder(tradeNo string) {
	createLock.Lock()
	var rcm *refCountedMutex
	if v, ok := orderLocks.Load(tradeNo); ok {
		rcm = v.(*refCountedMutex)
	} else {
		rcm = &refCountedMutex{}
		orderLocks.Store(tradeNo, rcm)
	}
	rcm.refCount++
	createLock.Unlock()
	rcm.mu.Lock()
}

// UnlockOrder 释放给定订单号的锁
func UnlockOrder(tradeNo string) {
	v, ok := orderLocks.Load(tradeNo)
	if !ok {
		return
	}
	rcm := v.(*refCountedMutex)
	rcm.mu.Unlock()

	createLock.Lock()
	rcm.refCount--
	if rcm.refCount == 0 {
		orderLocks.Delete(tradeNo)
	}
	createLock.Unlock()
}

// 老订单按当时发给支付网关的金额字符串核对，避免浮点尾差。
func paymentAmountMatches(actual string, expected float64, precision int) bool {
	if len(actual) == 0 || len(actual) > 40 || strings.Trim(actual, "0123456789.") != "" {
		return false
	}
	paid, err := decimal.NewFromString(actual)
	if err != nil || !paid.IsPositive() {
		return false
	}
	quoted, err := decimal.NewFromString(strconv.FormatFloat(expected, 'f', precision, 64))
	return err == nil && quoted.Equal(paid)
}

func EpayNotify(c *gin.Context) {
	if !isEpayWebhookEnabled() {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 webhook 被拒绝 reason=webhook_disabled path=%q client_ip=%s", c.Request.URL.Path, c.ClientIP()))
		_, _ = c.Writer.Write([]byte("fail"))
		return
	}

	var params map[string]string

	if c.Request.Method == "POST" {
		// POST 请求：从 POST body 解析参数
		if err := c.Request.ParseForm(); err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 webhook POST 表单解析失败 path=%q client_ip=%s error=%q", c.Request.URL.Path, c.ClientIP(), err.Error()))
			_, _ = c.Writer.Write([]byte("fail"))
			return
		}
		params = lo.Reduce(lo.Keys(c.Request.PostForm), func(r map[string]string, t string, i int) map[string]string {
			r[t] = c.Request.PostForm.Get(t)
			return r
		}, map[string]string{})
	} else {
		// GET 请求：从 URL Query 解析参数
		params = lo.Reduce(lo.Keys(c.Request.URL.Query()), func(r map[string]string, t string, i int) map[string]string {
			r[t] = c.Request.URL.Query().Get(t)
			return r
		}, map[string]string{})
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 webhook 收到请求 path=%q client_ip=%s method=%s", c.Request.URL.Path, c.ClientIP(), c.Request.Method))

	if len(params) == 0 {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 webhook 参数为空 path=%q client_ip=%s", c.Request.URL.Path, c.ClientIP()))
		_, _ = c.Writer.Write([]byte("fail"))
		return
	}
	client := GetEpayClient()
	if client == nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 client 未初始化 path=%q client_ip=%s", c.Request.URL.Path, c.ClientIP()))
		_, err := c.Writer.Write([]byte("fail"))
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 webhook 响应写入失败 path=%q client_ip=%s error=%q", c.Request.URL.Path, c.ClientIP(), err.Error()))
		}
		return
	}
	verifyInfo, err := client.Verify(params)
	if err != nil || !verifyInfo.VerifyStatus {
		if _, writeErr := c.Writer.Write([]byte("fail")); writeErr != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 webhook 响应写入失败 path=%q client_ip=%s error=%q", c.Request.URL.Path, c.ClientIP(), writeErr.Error()))
		}
		if err != nil {
			logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 webhook 验签失败 path=%q client_ip=%s verify_error=%q", c.Request.URL.Path, c.ClientIP(), err.Error()))
		} else {
			logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 webhook 验签失败 path=%q client_ip=%s verify_status=false", c.Request.URL.Path, c.ClientIP()))
		}
		return
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 webhook 验签成功 trade_no=%s callback_type=%s trade_status=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, verifyInfo.TradeStatus, c.ClientIP()))

	if verifyInfo.TradeStatus == epay.StatusTradeSuccess {
		// 进程内锁只是优化；重复/并发回调的正确性由 RechargeEpay 的
		// 数据库行锁 + 事务内状态校验保证（多实例部署下同样安全）。
		LockOrder(verifyInfo.ServiceTradeNo)
		defer UnlockOrder(verifyInfo.ServiceTradeNo)
		order, err := model.FindTopUpByTradeNo(verifyInfo.ServiceTradeNo)
		if err != nil || order == nil || !paymentAmountMatches(verifyInfo.Money, order.Money, 2) {
			logger.LogWarn(c.Request.Context(), "易支付未查到匹配金额的订单 "+verifyInfo.ServiceTradeNo)
			c.String(http.StatusOK, "fail")
			return
		}
		alreadyDone, err := model.RechargeEpay(verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP())
		if err != nil {
			switch {
			case errors.Is(err, model.ErrTopUpNotFound):
				logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 回调订单不存在 trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
			case errors.Is(err, model.ErrPaymentMethodMismatch):
				logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 订单支付网关不匹配 trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
			case errors.Is(err, model.ErrTopUpStatusInvalid):
				logger.LogWarn(c.Request.Context(), fmt.Sprintf("易支付 订单状态非法 trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
			default:
				logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 充值处理失败 trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), err.Error()))
			}
			if _, writeErr := c.Writer.Write([]byte("fail")); writeErr != nil {
				logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 webhook 响应写入失败 trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), writeErr.Error()))
			}
			return
		}
		if alreadyDone {
			logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 重复回调幂等忽略 trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
		} else {
			logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 充值成功 trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
		}
	} else {
		logger.LogInfo(c.Request.Context(), fmt.Sprintf("易支付 webhook 忽略事件 trade_no=%s callback_type=%s trade_status=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, verifyInfo.TradeStatus, c.ClientIP()))
	}
	if _, writeErr := c.Writer.Write([]byte("success")); writeErr != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("易支付 webhook 响应写入失败 trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), writeErr.Error()))
	}
}

func RequestAmount(c *gin.Context) { previewTopUp(c, model.PaymentProviderEpay) }

func GetUserTopUps(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)
	keyword := c.Query("keyword")

	var (
		topups []*model.TopUp
		total  int64
		err    error
	)
	if keyword != "" {
		topups, total, err = model.SearchUserTopUps(userId, keyword, pageInfo)
	} else {
		topups, total, err = model.GetUserTopUps(userId, pageInfo)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

// GetAllTopUps 管理员获取全平台充值记录
func GetAllTopUps(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	keyword := c.Query("keyword")

	var (
		topups []*model.TopUp
		total  int64
		err    error
	)
	if keyword != "" {
		topups, total, err = model.SearchAllTopUps(keyword, pageInfo)
	} else {
		topups, total, err = model.GetAllTopUps(pageInfo)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

type AdminCompleteTopupRequest struct {
	TradeNo string `json:"trade_no"`
}

// AdminCompleteTopUp 管理员补单接口
func AdminCompleteTopUp(c *gin.Context) {
	var req AdminCompleteTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.TradeNo == "" {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	// 订单级互斥，防止并发补单
	LockOrder(req.TradeNo)
	defer UnlockOrder(req.TradeNo)

	if err := model.ManualCompleteTopUp(req.TradeNo, c.ClientIP()); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
