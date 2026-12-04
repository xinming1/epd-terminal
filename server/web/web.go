// Package web 内嵌管理后台前端静态资源（go:embed）。
// T19：Vue 3 CDN 单页应用，编译进二进制，无需外部静态服务器。
package web

import "embed"

//go:embed index.html
var assets embed.FS

// FS 返回内嵌静态资源文件系统。
func FS() embed.FS {
	return assets
}
