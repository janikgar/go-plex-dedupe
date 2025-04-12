package db

import (
	"time"

	"gorm.io/gorm"
)

type Track struct {
	gorm.Model
	ID          uint
	Location    string `gorm:"unique"`
	Checksum    string
	Title       string
	Artist      string
	AlbumArtist string
	Track       uint
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
