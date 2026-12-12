package libbox

import "github.com/sagernet/sing-box/experimental/jumperx/clash2box"

// ConvertClashConfig 把 Clash 配置里的节点和策略组转成 sing-box 出站的 JSON。
//
// 只转节点这一层：完整配置（TUN、规则、DNS、easytier 出站）由 app 自己的模型
// 生成。返回的 JSON 形状见 clash2box.Result；不支持的节点不会让整次导入失败，
// 而是出现在 skipped 里。
func ConvertClashConfig(content []byte) (string, error) {
	result, err := clash2box.Convert(content)
	if err != nil {
		return "", err
	}
	return result.JSON()
}
