package store

import "github.com/google/uuid"

// newID 生成 UUIDv4，作为业务主键。
func newID() string { return uuid.NewString() }
