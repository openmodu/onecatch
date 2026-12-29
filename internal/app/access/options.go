// Package access provides the same three session choices to all clients.
package access

const RemoteFullUnavailable = "远端执行暂不支持完全访问"

type Option struct {
	Value, Label, Description, Icon string
}

func Options() [3]Option {
	return [3]Option{
		{"read-only", "只读访问", "仅查看文件，不允许修改", "lock"},
		{"workspace-write", "工作区访问", "允许修改当前工作区内的文件", "shield-check"},
		{"full", "完全访问", "可联网并修改工作区外的文件", "shield-alert"},
	}
}

func For(value string) Option {
	options := Options()
	for _, opt := range options {
		if opt.Value == value {
			return opt
		}
	}
	return options[1]
}
