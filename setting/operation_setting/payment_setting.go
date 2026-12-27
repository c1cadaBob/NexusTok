package operation_setting

import (
	"crypto/x509"
	"encoding/base64"
	"errors"
	"maps"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/setting/config"
)

type PaymentSetting struct {
	AmountOptions  []int           `json:"amount_options"`
	AmountDiscount map[int]float64 `json:"amount_discount"` // 充值金额对应的折扣，例如 100 元 0.9 表示 100 元充值享受 9 折优惠

	ComplianceConfirmed    bool   `json:"compliance_confirmed"`
	ComplianceTermsVersion string `json:"compliance_terms_version"`
	ComplianceConfirmedAt  int64  `json:"compliance_confirmed_at"`
	ComplianceConfirmedBy  int    `json:"compliance_confirmed_by"`
	ComplianceConfirmedIP  string `json:"compliance_confirmed_ip"`

	EpaySignType           string `json:"epay_sign_type"`
	EpayMerchantPrivateKey string `json:"epay_merchant_private_key"` // 仅存储加密后的密文
	EpayPlatformPublicKey  string `json:"epay_platform_public_key"`
}

const CurrentComplianceTermsVersion = "v1"

const (
	EpaySignTypeMD5 = epay.SignTypeMD5
	EpaySignTypeRSA = epay.SignTypeRSA

	EpaySignTypeOptionKey           = "payment_setting.epay_sign_type"
	EpayMerchantPrivateKeyOptionKey = "payment_setting.epay_merchant_private_key"
	EpayPlatformPublicKeyOptionKey  = "payment_setting.epay_platform_public_key"
)

// 默认配置
var paymentSetting = PaymentSetting{
	AmountOptions:  []int{10, 20, 50, 100, 200, 500},
	AmountDiscount: map[int]float64{},
	EpaySignType:   EpaySignTypeMD5,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("payment_setting", &paymentSetting)
}

func GetPaymentSetting() *PaymentSetting {
	return &paymentSetting
}

func IsPaymentComplianceConfirmed() bool {
	return paymentSetting.ComplianceConfirmed &&
		paymentSetting.ComplianceTermsVersion == CurrentComplianceTermsVersion
}

func IsEpayOption(key string) bool {
	switch key {
	case "PayAddress", "EpayId", "EpayKey", EpaySignTypeOptionKey, EpayMerchantPrivateKeyOptionKey, EpayPlatformPublicKeyOptionKey:
		return true
	}
	return false
}

// PrepareEpayOptions 按一次保存后的配置校验，商户私钥只以密文进入数据库和配置缓存。
func PrepareEpayOptions(values map[string]string) (map[string]string, error) {
	common.OptionMapRWMutex.RLock()
	mode, private, public := paymentSetting.EpaySignType, paymentSetting.EpayMerchantPrivateKey, paymentSetting.EpayPlatformPublicKey
	common.OptionMapRWMutex.RUnlock()
	if v, ok := values[EpaySignTypeOptionKey]; ok {
		mode = v
	}
	if mode != EpaySignTypeMD5 && mode != EpaySignTypeRSA {
		return nil, errors.New("易支付签名类型必须为 MD5 或 RSA")
	}
	prepared := maps.Clone(values)
	raw, changed := values[EpayMerchantPrivateKeyOptionKey]
	if mode == EpaySignTypeRSA || changed {
		if !changed {
			raw, _ = common.DecryptUpstreamCredential(private)
		}
		key, err := epay.ParseRSAPrivateKey(raw)
		if err != nil || key.N.BitLen() < 2048 {
			return nil, errors.New("请提供有效的易支付商户 RSA 私钥，长度至少为 2048 位")
		}
		if changed {
			encrypted, err := common.EncryptUpstreamCredential(raw)
			if err != nil {
				return nil, errors.New("易支付商户私钥加密失败")
			}
			prepared[EpayMerchantPrivateKeyOptionKey] = encrypted
		}
	}
	v, changed := values[EpayPlatformPublicKeyOptionKey]
	if changed {
		public = v
	}
	if mode == EpaySignTypeRSA || changed {
		key, err := epay.ParseRSAPublicKey(public)
		if err != nil || key.N.BitLen() < 2048 {
			return nil, errors.New("请提供有效的易支付平台 RSA 公钥，长度至少为 2048 位")
		}
		if changed {
			// 只保存解析后的公钥，避免将粘贴文本中的附加内容回显到设置页。
			prepared[EpayPlatformPublicKeyOptionKey] = base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(key))
		}
	}
	return prepared, nil
}
