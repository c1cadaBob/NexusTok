package model

import (
	"crypto/hmac"
	"errors"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	AuthFlowPurposeRegistration  = "registration_email"
	AuthFlowPurposePasswordReset = "password_reset"
	AccountEmailLifetime         = 10 * time.Minute
)

type accountEmailChallenge struct {
	Digest      string `json:"digest"`
	Attempts    int    `json:"attempts"`
	AuthVersion int64  `json:"auth_version"`
}

// 每种用途与规范化邮箱只保留最新一份挑战。短码使用带盐哈希，重置链接使用随机长令牌的摘要。
func IssueAccountEmail(email string, user *User, codeOrHash string) (*AuthFlow, error) {
	flow := &AuthFlow{Intent: "pending", Purpose: AuthFlowPurposeRegistration, ExpiresAt: time.Now().Add(AccountEmailLifetime)}
	challenge := accountEmailChallenge{Digest: codeOrHash}
	if user != nil {
		flow.Purpose, flow.UserId = AuthFlowPurposePasswordReset, user.Id
		challenge.AuthVersion = user.AuthVersion
		challenge.Digest = authFlowTokenHash(codeOrHash)
	}
	flow.TokenHash = authFlowTokenHash(flow.Purpose + ":" + NormalizeEmail(email))
	payload, err := common.Marshal(challenge)
	if err != nil {
		return nil, err
	}
	flow.Payload = string(payload)
	err = DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token_hash"}},
		DoUpdates: clause.AssignmentColumns([]string{"user_id", "payload", "created_at", "intent", "expires_at", "consumed_at"}),
	}).Create(flow).Error
	return flow, err
}

// 只激活投递成功的当前批次。过期回调不能影响同一地址后续申请的验证码。
func CompleteAccountEmailDelivery(flow *AuthFlow, sent bool) error {
	query := DB.Model(&AuthFlow{}).Where("token_hash = ? AND payload = ? AND intent = ?", flow.TokenHash, flow.Payload, "pending")
	if !sent {
		return query.Delete(&AuthFlow{}).Error
	}
	return query.Update("intent", "sent").Error
}

func ConsumeRegistrationCode(email, code string) (bool, error) {
	accepted := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		key := authFlowTokenHash(AuthFlowPurposeRegistration + ":" + NormalizeEmail(email))
		// 先占用再读取，避免 SQLite 并发读事务升级写锁，也使失败次数按提交顺序累计。
		query := tx.Model(&AuthFlow{}).Where("token_hash = ? AND purpose = ?", key, AuthFlowPurposeRegistration)
		result := query.Session(&gorm.Session{}).Where("intent = 'sent' AND consumed_at IS NULL AND expires_at > ?", now).Update("consumed_at", now)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		var flow AuthFlow
		if err := query.First(&flow).Error; err != nil {
			return err
		}
		var state accountEmailChallenge
		if err := common.UnmarshalJsonStr(flow.Payload, &state); err != nil {
			return err
		}
		if len(code) == 6 && common.ValidatePasswordAndHash(code, state.Digest) {
			accepted = true
			return nil
		}
		state.Attempts++
		if state.Attempts >= EmailBindingMaxAttempts {
			return nil
		}
		data, err := common.Marshal(state)
		if err != nil {
			return err
		}
		return tx.Model(&flow).Updates(map[string]any{"payload": string(data), "consumed_at": nil}).Error
	})
	return accepted && err == nil, err
}

func ResetPasswordWithToken(email, token, password string) error {
	key := authFlowTokenHash(AuthFlowPurposePasswordReset + ":" + NormalizeEmail(email))
	var flow AuthFlow
	err := DB.Where("token_hash = ? AND purpose = ? AND intent = 'sent' AND consumed_at IS NULL AND expires_at > ?", key, AuthFlowPurposePasswordReset, time.Now()).First(&flow).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAuthFlowInvalid
		}
		return err
	}
	var state accountEmailChallenge
	if err := common.UnmarshalJsonStr(flow.Payload, &state); err != nil {
		return err
	}
	if !hmac.Equal([]byte(state.Digest), []byte(authFlowTokenHash(token))) {
		return ErrAuthFlowInvalid
	}
	return resetUserPassword(email, password, &flow, state.AuthVersion)
}
