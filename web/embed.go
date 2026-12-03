// Package web 通过 go:embed 提供控制台与回执记录页的静态 HTML 资源，
// 服务运行时不依赖工作目录中的前端文件。
package web

import "embed"

// IndexHTML 是切换控制台首页。
//
//go:embed index.html
var IndexHTML []byte

// RecordHTML 是带回执的切换记录页模板源。
//
//go:embed record.html
var RecordHTML []byte

// Files 是全部嵌入资源，供 html/template 解析。
//
//go:embed index.html record.html
var Files embed.FS
