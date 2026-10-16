package geo

import "errors"

// ErrServerNotFound 表示目标服务器不存在。
//
// 导出是因为 server 层的 API handler 需要据此返回 404。
var ErrServerNotFound = errors.New("服务器不存在")
