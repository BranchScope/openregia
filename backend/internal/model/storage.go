package model

import "time"

const (
	StoreMedia      = "media"
	StoreRecordings = "recordings"
	StorePodcasts   = "podcasts"
	StoreBackup     = "backup"
)

type StorageLocation struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	Type       string `gorm:"index" json:"type"`
	Name       string `json:"name"`
	Adapter    string `gorm:"default:local" json:"adapter"` // local, s3, sftp
	Path       string `json:"path"`
	QuotaBytes int64  `json:"quota_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
	BinBytes   int64  `gorm:"-" json:"bin_bytes"` // what was deleted, and can still be put back

	S3Endpoint  string `json:"s3_endpoint"`
	S3Region    string `json:"s3_region"`
	S3Bucket    string `json:"s3_bucket"`
	S3AccessKey string `json:"s3_access_key"`
	S3SecretKey string `gorm:"serializer:secret" json:"-"`
	S3PathStyle bool   `json:"s3_path_style"`

	SftpHost     string `json:"sftp_host"`
	SftpPort     int    `json:"sftp_port"`
	SftpUser     string `json:"sftp_user"`
	SftpPassword string `gorm:"serializer:secret" json:"-"`
	SftpKey      string `gorm:"serializer:secret" json:"-"`
	SftpHostKey  string `json:"sftp_host_key"`

	SecretKey string `gorm:"-" json:"secret_key,omitempty"` // write only
	Password  string `gorm:"-" json:"password,omitempty"`   // write only
	Stations  int64  `gorm:"-" json:"stations"`

	MoveTo      uint       `json:"move_to"`   // everything is being moved to this storage
	MirrorID    uint       `json:"mirror_id"` // second copy, used when this storage does not respond
	MirrorAt    *time.Time `json:"mirror_at"`
	MirrorError string     `json:"mirror_error"`
	Doubles     string     `json:"-"`                           // look for the same recordings: once, always. Empty: no
	Xray        string     `json:"-"`                           // look for the files with something wrong: the same
	Details     string     `json:"-"`                           // look for the missing details: the same
	AcoustID    string     `gorm:"serializer:secret" json:"-"`  // key of who wants the tracks recognized by their sound
	Singing     string     `json:"-"`                           // listen for where the singing starts: once, always. Empty: no
	Transfer    any        `gorm:"-" json:"transfer,omitempty"` // progress of a copy under way
}
