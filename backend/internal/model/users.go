package model

import (
	"slices"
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
	Roles         []Role    `gorm:"many2many:user_roles;constraint:OnDelete:CASCADE" json:"roles"` // those that count right now: see AfterFind

	Access     map[uint]Stay      `gorm:"serializer:json;type:jsonb" json:"access,omitempty"` // the roles that have a beginning or an end
	AccessTold map[uint]time.Time `gorm:"serializer:json;type:jsonb" json:"-"`                // the ends that were announced the day before
	SetBy      uint               `gorm:"not null;default:0" json:"-"`                        // who else touched the password or the roles last, and when
	SetAt      *time.Time         `json:"-"`

	Given       []Role `gorm:"-" json:"-"` // all the roles, also those that have ended or have not begun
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

// AfterFind only tells the frontend that 2FA is on, never the secret. Here a role that has ended stops counting too, for
// whoever reads a user and in whatever way.
func (u *User) AfterFind(*gorm.DB) error {
	u.TwoFA = u.TotpSecret != ""
	if u.Given = u.Roles; len(u.Access) > 0 {
		now := time.Now()
		u.Roles = slices.DeleteFunc(slices.Clone(u.Given), func(r Role) bool { return !u.Access[r.ID].Now(now) })
	}
	return nil
}

// Until is when the last of the roles ends. Nil: one goes on for ever.
func (u *User) Until() (end *time.Time) {
	for _, r := range u.Roles {
		x := u.Access[r.ID].Until
		if x == nil {
			return nil
		}
		if end == nil || x.After(*end) {
			end = x
		}
	}
	return end
}

// Lasts is u with only the roles that go on until then. Nil: for ever.
func (u *User) Lasts(until *time.Time) *User {
	x := *u
	x.Roles = slices.DeleteFunc(slices.Clone(u.Roles), func(r Role) bool {
		end := u.Access[r.ID].Until
		return end != nil && (until == nil || until.After(*end))
	})
	return &x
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
	Air       uint      `gorm:"not null;default:0" json:"-"` // the station where somebody with an end went live from here: see core.StillOnAir
}

type ApiKey struct {
	ID        string     `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"index" json:"user_id"`
	Hash      string     `json:"-"`
	Comment   string     `json:"comment"`
	CreatedAt time.Time  `json:"created_at"`
	LastUsed  *time.Time `json:"last_used"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	EndsTold  *time.Time `json:"-"`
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
