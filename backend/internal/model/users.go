package model

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	Email         string    `gorm:"uniqueIndex;not null" json:"email"`
	Name          string    `json:"name"`
	PasswordHash  string    `json:"-"`
	Locale        string    `json:"locale"` // empty = the browser's language
	Theme         string    `gorm:"default:system" json:"theme"`
	Ease          *Ease     `gorm:"serializer:json;type:jsonb" json:"ease"` // nil: never chosen, the browser decides
	TotpSecret    string    `gorm:"serializer:secret" json:"-"`
	RecoveryCodes []string  `gorm:"serializer:json;type:jsonb" json:"-"`
	Panel         *Panel    `gorm:"serializer:json;type:jsonb" json:"panel,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	Roles         []Role    `gorm:"many2many:user_roles;constraint:OnDelete:CASCADE" json:"roles"`

	Password    string `gorm:"-" json:"password,omitempty"`
	RoleIDs     []uint `gorm:"-" json:"role_ids,omitempty"`
	TwoFA       bool   `gorm:"-" json:"two_factor"`
	IsSuperRole bool   `gorm:"-" json:"is_admin"`
}

// Ease is what makes the pages easier to read for somebody: see frontend/src/lib/ease.ts.
type Ease struct {
	Text     int    `json:"text"` // in percent
	Contrast bool   `json:"contrast"`
	Font     string `json:"font"`
	Still    bool   `json:"still"`
}

// AfterFind only tells the frontend that 2FA is on, never the secret.
func (u *User) AfterFind(*gorm.DB) error {
	u.TwoFA = u.TotpSecret != ""
	return nil
}

type Role struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	Name        string           `gorm:"not null" json:"name"`
	IsSuper     bool             `json:"is_super"`
	Global      []string         `gorm:"serializer:json;type:jsonb" json:"global"`
	Permissions []RolePermission `gorm:"constraint:OnDelete:CASCADE" json:"stations"`
	UserCount   int64            `gorm:"-" json:"user_count"`
}

// RolePermission lists the actions granted to a role on a single station.
type RolePermission struct {
	ID        uint     `gorm:"primaryKey" json:"-"`
	RoleID    uint     `gorm:"index" json:"-"`
	StationID uint     `gorm:"index" json:"station_id"`
	Actions   []string `gorm:"serializer:json;type:jsonb" json:"actions"`
}

type Session struct {
	ID        string    `gorm:"primaryKey" json:"id"` // sha256 of the token
	UserID    uint      `gorm:"index" json:"-"`
	TwoFAOk   bool      `json:"-"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	CreatedAt time.Time `json:"created_at"`
	LastSeen  time.Time `json:"last_seen"`
	ExpiresAt time.Time `gorm:"index" json:"expires_at"`
	Current   bool      `gorm:"-" json:"current"`
}

type ApiKey struct {
	ID        string     `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"user_id"`
	Hash      string     `json:"-"`
	Comment   string     `json:"comment"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
	User      *User      `gorm:"constraint:OnDelete:CASCADE" json:"user,omitempty"`
	Secret    string     `gorm:"-" json:"secret,omitempty"`
}

type Passkey struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	CredID    []byte     `gorm:"uniqueIndex" json:"-"`
	Data      []byte     `json:"-"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
}

// LoginToken is for password recovery and single-use sign-in links.
type LoginToken struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"index"`
	Hash      string `gorm:"uniqueIndex"`
	ExpiresAt time.Time
}

type SettingRow struct {
	Key   string `gorm:"primaryKey"`
	Value []byte `gorm:"type:jsonb"`
}

type AuditLog struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time      `gorm:"index" json:"created_at"`
	UserID    uint           `json:"user_id"`
	UserName  string         `json:"user_name"`
	Operation string         `json:"operation"` // create, update, delete, action
	Class     string         `json:"class"`
	TargetID  string         `json:"target_id"`
	Target    string         `json:"target"`
	StationID uint           `gorm:"index" json:"station_id"`
	Changes   map[string]any `gorm:"serializer:json;type:jsonb" json:"changes"`
	Change    int64          `gorm:"index" json:"change"` // see core/undo.go
	Access    string         `json:"-"`                   // the permission it took
	UndoneAt  *time.Time     `json:"undone_at"`
	CanUndo   bool           `gorm:"-" json:"can_undo"`
}
