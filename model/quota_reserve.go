package model

import (
	"context"
	"errors"
	"fmt"

	"github.com/c1cadaBob/NexusTok/common"
	"gorm.io/gorm"
)

type cacheQuotaResult int

const (
	cacheQuotaInsufficient cacheQuotaResult = iota
	cacheQuotaOK
	cacheQuotaMiss
)

const userQuotaDeltaScript = `
if tonumber(redis.call('HGET', KEYS[1], 'Id') or '0') ~= tonumber(ARGV[2])
  or tonumber(redis.call('HGET', KEYS[1], 'CacheSchema') or '0') ~= tonumber(ARGV[3])
  or redis.call('HEXISTS', KEYS[1], 'Quota') == 0 then
  return -1
end
redis.call('HINCRBY', KEYS[1], 'Quota', ARGV[1])
return 1`

const tokenQuotaDeltaScript = `
if tonumber(redis.call('HGET', KEYS[1], 'Id') or '0') ~= tonumber(ARGV[2])
  or redis.call('HEXISTS', KEYS[1], 'RemainQuota') == 0
  or redis.call('HEXISTS', KEYS[1], 'UsedQuota') == 0 then
  return -1
end
redis.call('HINCRBY', KEYS[1], 'RemainQuota', tonumber(ARGV[1]))
redis.call('HINCRBY', KEYS[1], 'UsedQuota', -tonumber(ARGV[1]))
redis.call('HSET', KEYS[1], 'AccessedTime', ARGV[3])
return 1`

func quotaResultFromLua(result int, err error) (cacheQuotaResult, error) {
	if err != nil {
		return cacheQuotaMiss, err
	}
	switch result {
	case 1:
		return cacheQuotaOK, nil
	case 0:
		return cacheQuotaInsufficient, nil
	default:
		return cacheQuotaMiss, nil
	}
}

func cacheApplyUserQuotaDelta(userID int, delta int64) (cacheQuotaResult, error) {
	result, err := common.RDB.Eval(context.Background(), userQuotaDeltaScript,
		[]string{getUserCacheKey(userID)}, delta, userID, userCacheSchemaVersion).Int()
	return quotaResultFromLua(result, err)
}

func cacheApplyTokenQuotaDelta(id int, key string, delta int64) (cacheQuotaResult, error) {
	result, err := common.RDB.Eval(context.Background(), tokenQuotaDeltaScript,
		[]string{getTokenCacheKey(key)}, delta, id, common.GetTimestamp()).Int()
	return quotaResultFromLua(result, err)
}

// QuotaAccount 统一描述同一次扣费涉及的资金来源和令牌。正差额扣款，负差额返还。
type QuotaAccount struct {
	UserID         int
	SubscriptionID int
	TokenID        int
	TokenKey       string
}

var (
	ErrWalletInsufficient      = errors.New("钱包额度不足")
	ErrTokenInsufficient       = errors.New("令牌额度不足")
	ErrSettlementCommitUnknown = errors.New("额度事务提交结果未知，请对账")
)

// 仅在提交后失效缓存。即使缓存失效失败，下一次预扣仍由数据库条件更新裁决。
func (a QuotaAccount) transaction(apply func(*gorm.DB) error) error {
	committing := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := apply(tx); err != nil {
			return err
		}
		committing = true
		return nil
	})
	if err != nil && !committing {
		return err
	}
	if common.RedisEnabled {
		if a.SubscriptionID == 0 && a.UserID > 0 {
			if cacheErr := invalidateUserCache(a.UserID); cacheErr != nil {
				common.SysError(fmt.Sprintf("用户 %d 余额缓存失效失败", a.UserID))
			}
		}
		if a.TokenID > 0 && a.TokenKey != "" {
			if cacheErr := common.RedisDelKey(getTokenCacheKey(a.TokenKey)); cacheErr != nil {
				common.SysError(fmt.Sprintf("令牌 %d 额度缓存失效失败", a.TokenID))
			}
		}
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSettlementCommitUnknown, err)
	}
	return nil
}

func (a QuotaAccount) applyToken(tx *gorm.DB, delta int, reserve bool) error {
	if a.TokenID == 0 || delta == 0 {
		return nil
	}
	q := tx.Model(&Token{})
	if !reserve {
		q = q.Unscoped()
	}
	q = q.Where("id = ?", a.TokenID)
	if a.UserID > 0 {
		q = q.Where("user_id = ?", a.UserID)
	}
	if reserve {
		q = q.Where("(unlimited_quota = ? OR remain_quota >= ?)", true, delta)
	}
	result := q.Updates(map[string]any{
		"remain_quota":  gorm.Expr("remain_quota - ?", delta),
		"used_quota":    gorm.Expr("used_quota + ?", delta),
		"accessed_time": common.GetTimestamp(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	if reserve {
		var token Token
		if err := tx.Select("id").First(&token, a.TokenID).Error; err != nil {
			return err
		}
		return ErrTokenInsufficient
	}
	return gorm.ErrRecordNotFound
}

func (a QuotaAccount) applyWallet(tx *gorm.DB, delta int, reserve bool) error {
	if delta < 0 {
		return increaseUserQuota(tx, a.UserID, -delta)
	}
	q := tx.Model(&User{}).Where("id = ?", a.UserID)
	if reserve {
		q = q.Where("quota >= ?", delta)
	}
	result := q.Update("quota", gorm.Expr("quota - ?", delta))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	var user User
	if err := tx.Select("id").First(&user, a.UserID).Error; err != nil {
		return err
	}
	return ErrWalletInsufficient
}

// Reserve 对初次钱包预扣和追加预留分别执行原有余额规则。订阅追加始终严格检查套餐上限。
func (a QuotaAccount) Reserve(amount int, additional bool) error {
	if amount < 0 || amount > common.MaxQuota {
		return errors.New("预扣额度越界")
	}
	if amount == 0 {
		return nil
	}
	return a.transaction(func(tx *gorm.DB) error {
		if a.SubscriptionID > 0 {
			if _, err := applySubscriptionDelta(tx, a.SubscriptionID, int64(amount), false); err != nil {
				return err
			}
		} else if err := a.applyWallet(tx, amount, !additional); err != nil {
			return err
		}
		return a.applyToken(tx, amount, true)
	})
}

// Settle 资金和令牌始终同事务写入。订阅超限只限制资金来源，令牌仍计入完整用量。
func (a QuotaAccount) Settle(delta int) (int64, error) {
	return a.settle(delta, nil)
}

func (a QuotaAccount) settle(delta int, mark func(*gorm.DB) error) (int64, error) {
	if delta == 0 {
		return 0, nil
	}
	if delta < -common.MaxWalletQuota || delta > common.MaxWalletQuota {
		return 0, ErrWalletQuotaLimitExceeded
	}
	applied := int64(delta)
	err := a.transaction(func(tx *gorm.DB) error {
		if mark != nil {
			if err := mark(tx); err != nil {
				return err
			}
		}
		if a.SubscriptionID > 0 {
			var err error
			applied, err = applySubscriptionDelta(tx, a.SubscriptionID, int64(delta), true)
			if err != nil {
				return err
			}
		} else if err := a.applyWallet(tx, delta, false); err != nil {
			return err
		}
		return a.applyToken(tx, delta, false)
	})
	if err != nil {
		return 0, err
	}
	if delta < 0 && a.SubscriptionID == 0 {
		rearmWalletReminder(a.UserID)
	}
	if int64(delta) > applied {
		common.SysLog(fmt.Sprintf("订阅 %d 结算时额度已用尽，未覆盖额度 %d", a.SubscriptionID, int64(delta)-applied))
	}
	return applied, nil
}

func TryReserveUserQuota(id, quota int) (bool, error) {
	err := (QuotaAccount{UserID: id}).Reserve(quota, false)
	if errors.Is(err, ErrWalletInsufficient) {
		return false, nil
	}
	return err == nil, err
}

func TryReserveTokenQuota(id int, key string, quota int, unlimited bool) (bool, error) {
	if quota < 0 || id <= 0 {
		return false, errors.New("令牌预扣参数无效")
	}
	account := QuotaAccount{TokenID: id, TokenKey: key}
	err := account.transaction(func(tx *gorm.DB) error { return account.applyToken(tx, quota, !unlimited) })
	if errors.Is(err, ErrTokenInsufficient) {
		return false, nil
	}
	return err == nil, err
}

// 任务原额度同时充当差额结算的比较条件，两个轮询者不能对同一快照重复退款。
func (a QuotaAccount) SettleTask(task *Task, actual int) error {
	if actual < 0 || task.Quota < 0 {
		return errors.New("无效的任务额度")
	}
	_, err := a.settle(actual-task.Quota, func(tx *gorm.DB) error {
		result := tx.Model(&Task{}).Where("id = ? AND user_id = ? AND quota = ?", task.ID, a.UserID, task.Quota).Update("quota", actual)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("任务不存在或额度已变更")
		}
		return nil
	})
	if err == nil {
		task.Quota = actual
	}
	return err
}

func (a QuotaAccount) RefundMidjourney(task *Midjourney) error {
	if task.Quota < 0 {
		return errors.New("无效的任务额度")
	}
	_, err := a.settle(-task.Quota, func(tx *gorm.DB) error {
		result := tx.Model(&Midjourney{}).Where("id = ? AND user_id = ? AND quota = ?", task.Id, a.UserID, task.Quota).Update("quota", 0)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("旧版任务不存在或已退款")
		}
		return nil
	})
	if err == nil {
		task.Quota = 0
	}
	return err
}
