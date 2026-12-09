package main

import _ "embed"

// schema.sql 是数据库结构的唯一来源，编译期嵌入，部署时无需带 SQL 文件。
//
//go:embed schema.sql
var schemaSQL string
