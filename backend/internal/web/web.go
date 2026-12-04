// Package web 内嵌调试台静态资源，随服务二进制分发。
package web

import "embed"

//go:embed all:static
var FS embed.FS
