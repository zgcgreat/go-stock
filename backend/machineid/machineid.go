package machineid

import (
	"fmt"
	"runtime"

	machineidlib "github.com/denisbrodbeck/machineid"
)

var buildKey string

func Init(key string) {
	buildKey = key
}

func GetMachineId() string {
	// 不设仓库内置 salt：未注入 BuildKey 时使用空 salt（ProtectedID 仍可稳定生成机器标识），
	// 避免把赞助码解密密钥硬编码在机器码派生逻辑里。
	salt := buildKey

	id, err := machineidlib.ProtectedID(salt)
	if err != nil {
		id, err = machineidlib.ID()
		if err != nil {
			return fmt.Sprintf("fallback-%s-%d", runtime.GOOS, 0)
		}
	}

	return id
}
