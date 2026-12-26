package model

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
)

var walletReminders sync.Map

// WalletReminder 用一次性编号识别本轮提醒，防止迟到的发送失败清掉下一轮标记。
type WalletReminder struct {
	Balance int
	userID  int
	claim   string
}

func walletReminderKey(userID int) string { return fmt.Sprintf("quota_reminded:%d", userID) }

// ClaimWalletReminder 只根据已提交的余额判断。Redis 不可用时跳过通知，避免多节点重复发送。
func ClaimWalletReminder(userID int, claim bool) (*WalletReminder, error) {
	var user User
	if err := DB.Select("quota", "setting").First(&user, userID).Error; err != nil {
		return nil, err
	}
	threshold := user.GetSetting().QuotaWarningThreshold
	if threshold == 0 {
		threshold = float64(common.QuotaRemindThreshold)
	}
	key := walletReminderKey(userID)
	if float64(user.Quota) >= threshold {
		if common.RedisEnabled {
			return nil, common.RedisDelKey(key)
		}
		walletReminders.Delete(userID)
		return nil, nil
	}
	if !claim {
		return nil, nil
	}
	mark := &WalletReminder{Balance: user.Quota, userID: userID, claim: common.GetUUID()}
	if common.RedisEnabled {
		ok, err := common.RDB.SetNX(context.Background(), key, mark.claim, 30*24*time.Hour).Result()
		if err != nil || !ok {
			return nil, err
		}
	} else if _, loaded := walletReminders.LoadOrStore(userID, mark.claim); loaded {
		return nil, nil
	}
	return mark, nil
}

func (r *WalletReminder) Release() error {
	if !common.RedisEnabled {
		walletReminders.CompareAndDelete(r.userID, r.claim)
		return nil
	}
	return common.RDB.Eval(context.Background(), `if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`, []string{walletReminderKey(r.userID)}, r.claim).Err()
}

func rearmWalletReminder(userID int) {
	if !common.RedisEnabled {
		if _, ok := walletReminders.Load(userID); !ok {
			return
		}
	}
	if _, err := ClaimWalletReminder(userID, false); err != nil {
		common.SysError(fmt.Sprintf("用户 %d 恢复额度提醒失败 %v", userID, err))
	}
}
