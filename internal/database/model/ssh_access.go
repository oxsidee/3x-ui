package model

type SshAccess struct {
	Id           int               `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	Name         string            `json:"name" gorm:"uniqueIndex;not null" example:"RU-2"`
	Host         string            `json:"host" example:"203.0.113.10"`
	Port         int               `json:"port" gorm:"default:22" example:"22"`
	Username     string            `json:"username" gorm:"not null" example:"root"`
	AuthType     string            `json:"authType" gorm:"column:auth_type;not null" example:"password"`
	Secret       string            `json:"-" gorm:"column:secret"`
	Passphrase   string            `json:"-" gorm:"column:passphrase"`
	SudoPassword string            `json:"-" gorm:"column:sudo_password;not null;default:''"`
	KnownHosts   map[string]string `json:"knownHosts" gorm:"serializer:json;column:known_hosts"`
	CreatedAt    int64             `json:"createdAt" gorm:"autoCreateTime:milli" example:"1710000000000"`
	UpdatedAt    int64             `json:"updatedAt" gorm:"autoUpdateTime:milli" example:"1710000000000"`
}
