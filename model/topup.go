package model

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type TopUp struct {
	Id     int   `json:"id"`
	UserId int   `json:"user_id" gorm:"index"`
	Amount int64 `json:"amount"`
	// 旧订单没有快照，按原网关换算。小数购买单位只用于展示，不能反推到账额度。
	CreditQuota      *int     `json:"credit_quota,omitempty" gorm:"type:bigint"`
	FractionalUnits  *float64 `json:"fractional_units,omitempty"`
	CheckoutMoney    *float64 `json:"checkout_money,omitempty"`
	CheckoutCurrency *string  `json:"checkout_currency,omitempty" gorm:"type:varchar(8)"`
	CheckoutProduct  *string  `json:"-" gorm:"type:varchar(255)"`
	Money            float64  `json:"money"`
	TradeNo          string   `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod    string   `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider  string   `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	CreateTime       int64    `json:"create_time"`
	CompleteTime     int64    `json:"complete_time"`
	Status           string   `json:"status"`
}

const (
	PaymentMethodStripe       = "stripe"
	PaymentMethodCreem        = "creem"
	PaymentMethodWaffo        = "waffo"
	PaymentMethodWaffoPancake = "waffo_pancake"
	PaymentMethodBalance      = "balance"
)

const (
	PaymentProviderEpay         = "epay"
	PaymentProviderStripe       = "stripe"
	PaymentProviderCreem        = "creem"
	PaymentProviderWaffo        = "waffo"
	PaymentProviderWaffoPancake = "waffo_pancake"
	PaymentProviderBalance      = "balance"
)

var (
	ErrPaymentMethodMismatch    = errors.New("payment method mismatch")
	ErrTopUpNotFound            = errors.New("topup not found")
	ErrTopUpStatusInvalid       = errors.New("topup status invalid")
	ErrInvalidTopUpQuota        = errors.New("invalid top-up quota")
	ErrTopUpQuotaLimitExceeded  = errors.New("top-up quota limit exceeded")
	ErrWalletQuotaLimitExceeded = errors.New("wallet quota limit exceeded")
)

func (topUp *TopUp) Insert() error {
	var err error
	err = DB.Create(topUp).Error
	return err
}

func topUpQuotaMaxCurrent(creditedQuota int) (int, error) {
	if creditedQuota <= 0 || creditedQuota > common.MaxWalletQuota {
		return 0, ErrInvalidTopUpQuota
	}
	return common.MaxWalletQuota - creditedQuota, nil
}

// ValidateTopUpQuotaCapacity performs the user-facing pre-payment check. The
// settlement path repeats the same invariant with an atomic conditional
// update, because the wallet balance can change after checkout creation.
func ValidateTopUpQuotaCapacity(userId int, creditedQuota int) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	var user User
	if err := DB.Select("quota").Where("id = ?", userId).First(&user).Error; err != nil {
		return err
	}
	if user.Quota > maxCurrentQuota {
		return ErrTopUpQuotaLimitExceeded
	}
	return nil
}

// creditTopUpQuota atomically enforces the wallet ceiling while adding quota.
// Keeping the predicate and increment in one UPDATE prevents two
// concurrent callbacks from both passing a separate read/check.
func creditTopUpQuota(tx *gorm.DB, userId int, creditedQuota int, updates map[string]any) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	updateFields := make(map[string]any, len(updates)+1)
	maps.Copy(updateFields, updates)
	updateFields["quota"] = gorm.Expr("quota + ?", creditedQuota)

	result := tx.Model(&User{}).
		Where("id = ? AND quota <= ?", userId, maxCurrentQuota).
		Updates(updateFields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}

	var count int64
	if err := tx.Model(&User{}).Where("id = ?", userId).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return ErrTopUpQuotaLimitExceeded
}

func (topUp *TopUp) Update() error {
	var err error
	err = DB.Save(topUp).Error
	return err
}

func GetTopUpById(id int) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("id = ?", id).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func GetTopUpByTradeNo(tradeNo string) *TopUp {
	o, _ := FindTopUpByTradeNo(tradeNo)
	return o
}

// 查询失败时保留数据库错误，回调方可据此请求重试。
func FindTopUpByTradeNo(tradeNo string) (*TopUp, error) {
	if tradeNo == "" {
		return nil, nil
	}
	var order TopUp
	err := DB.Where("trade_no = ?", tradeNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

func UpdatePendingTopUpStatus(tradeNo string, expectedPaymentProvider string, targetStatus string) error {
	if tradeNo == "" {
		return errors.New("未提供支付单号")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopUpNotFound
			}
			return err
		}
		if expectedPaymentProvider != "" && topUp.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}

		return tx.Model(topUp).Where("status = ?", common.TopUpStatusPending).Updates(map[string]any{"status": targetStatus, "complete_time": common.GetTimestamp()}).Error
	})
}

// topUpQueryWindowSeconds 限制充值记录查询的时间窗口（秒）。
const topUpQueryWindowSeconds int64 = 30 * 24 * 60 * 60

// topUpQueryCutoff 返回允许查询的最早 create_time（秒级 Unix 时间戳）。
func topUpQueryCutoff() int64 {
	return common.GetTimestamp() - topUpQueryWindowSeconds
}

func GetUserTopUps(userId int, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	// Start transaction
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	cutoff := topUpQueryCutoff()

	// Get total count within transaction
	err = tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, cutoff).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated topups within same transaction
	err = tx.Where("user_id = ? AND create_time >= ?", userId, cutoff).Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Commit transaction
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// GetAllTopUps 获取全平台的充值记录（管理员使用，不限制时间窗口）
func GetAllTopUps(pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err = tx.Model(&TopUp{}).Count(&total).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// searchTopUpCountHardLimit 搜索充值记录时 COUNT 的安全上限，
// 防止对超大表执行无界 COUNT 触发 DoS。
const searchTopUpCountHardLimit = 10000

// SearchUserTopUps 按订单号搜索某用户的充值记录
func SearchUserTopUps(userId int, keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, topUpQueryCutoff())
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to count search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// SearchAllTopUps 按订单号搜索全平台充值记录（管理员使用，不限制时间窗口）
func SearchAllTopUps(keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{})
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to count search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError("failed to search topups: " + err.Error())
		return nil, 0, errors.New("搜索充值记录失败")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// 老版原生 Stripe 与 Creem 共用 ref_ 前缀，无法确定渠道时拒绝猜测额度。
// 老版易支付订单允许使用自定义支付方式名，不能仅凭方式名判断网关。
func (o *TopUp) creditedQuota() (int, error) {
	if o.CreditQuota != nil {
		q := *o.CreditQuota
		if _, err := topUpQuotaMaxCurrent(q); err != nil {
			return 0, err
		}
		return q, nil
	}
	provider := o.PaymentProvider
	if provider == "" && strings.HasPrefix(o.TradeNo, "ref_") {
		if o.PaymentMethod != PaymentMethodCreem && o.PaymentMethod != PaymentMethodStripe {
			return 0, ErrInvalidTopUpQuota
		}
		provider = o.PaymentMethod
	}
	value := decimal.NewFromInt(o.Amount)
	if provider != PaymentProviderCreem {
		if !(common.QuotaPerUnit > 0) || math.IsInf(common.QuotaPerUnit, 0) {
			return 0, ErrInvalidTopUpQuota
		}
		if provider == PaymentProviderStripe {
			if !(o.Money > 0) || math.IsInf(o.Money, 0) {
				return 0, ErrInvalidTopUpQuota
			}
			value = decimal.NewFromFloat(o.Money)
		}
		value = value.Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	}
	quota, err := common.WalletQuotaFromDecimalStrict(value)
	if err != nil || quota <= 0 {
		return 0, ErrInvalidTopUpQuota
	}
	return quota, nil
}

func (o *TopUp) PaymentAmount() float64 {
	if o.CheckoutMoney != nil {
		return *o.CheckoutMoney
	}
	return o.Money
}

// 自动回调和人工补单共用同一订单行锁、状态转换与钱包上限检查。
// 只有首次提交成功才刷新缓存、写入充值日志。
type topUpFulfillment struct {
	provider, callerIP                 string
	method, stripeCustomer, creemEmail string
}

func (f topUpFulfillment) complete(tradeNo string) (bool, error) {
	if strings.TrimSpace(tradeNo) == "" {
		return false, ErrTopUpNotFound
	}
	var order TopUp
	var quota int
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("trade_no = ?", tradeNo).First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopUpNotFound
			}
			return err
		}
		if f.provider != "" && order.PaymentProvider != f.provider {
			return ErrPaymentMethodMismatch
		}
		if order.Status == common.TopUpStatusSuccess {
			return nil
		}
		if order.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		var err error
		quota, err = order.creditedQuota()
		if err != nil {
			return err
		}
		if f.method != "" {
			order.PaymentMethod = f.method
		}
		res := tx.Model(&order).Where("status = ?", common.TopUpStatusPending).Updates(map[string]any{
			"status": common.TopUpStatusSuccess, "complete_time": common.GetTimestamp(), "payment_method": order.PaymentMethod,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrTopUpStatusInvalid
		}
		updates := map[string]any{}
		if f.stripeCustomer != "" {
			updates["stripe_customer"] = f.stripeCustomer
		}
		if f.creemEmail != "" {
			updates["email"] = gorm.Expr("CASE WHEN email = '' OR email IS NULL THEN ? ELSE email END", f.creemEmail)
		}
		return creditTopUpQuota(tx, order.UserId, quota, updates)
	})
	if err != nil {
		return false, err
	}
	if quota == 0 {
		return true, nil
	}
	source := f.provider
	title := "在线充值成功"
	if source == "" {
		source = "admin"
		title = "管理员补单成功"
	}
	syncCreditUserQuotaCache(order.UserId, quota, source)
	RecordTopupLog(order.UserId, fmt.Sprintf("%s，订单号 %s，充值额度 %s，订单金额 %.2f", title, order.TradeNo, logger.FormatQuota(quota), order.PaymentAmount()), f.callerIP, order.PaymentMethod, source)
	return false, nil
}

func ManualCompleteTopUp(tradeNo, callerIP string) error {
	_, err := (topUpFulfillment{callerIP: callerIP}).complete(tradeNo)
	return err
}

func RechargeEpay(tradeNo, method, callerIP string) (bool, error) {
	return (topUpFulfillment{provider: PaymentProviderEpay, method: method, callerIP: callerIP}).complete(tradeNo)
}

func Recharge(tradeNo, customerID, callerIP string) error {
	_, err := (topUpFulfillment{provider: PaymentProviderStripe, stripeCustomer: customerID, callerIP: callerIP}).complete(tradeNo)
	return err
}

func RechargeCreem(tradeNo, customerEmail, _, callerIP string) error {
	_, err := (topUpFulfillment{provider: PaymentProviderCreem, creemEmail: customerEmail, callerIP: callerIP}).complete(tradeNo)
	return err
}

func RechargeWaffo(tradeNo, callerIP string) error {
	_, err := (topUpFulfillment{provider: PaymentProviderWaffo, callerIP: callerIP}).complete(tradeNo)
	return err
}

func RechargeWaffoPancake(tradeNo string) error {
	_, err := (topUpFulfillment{provider: PaymentProviderWaffoPancake}).complete(tradeNo)
	return err
}
