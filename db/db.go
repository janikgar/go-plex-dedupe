package db

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/janikgar/go-plex-dedupe/types"
	"gorm.io/gorm"
)

type DB struct {
	location string
	logger   *slog.Logger
	db       *gorm.DB
}

func Open(location string, logger *slog.Logger) (d *DB, err error) {
	var thisDB *gorm.DB

	d = &DB{
		logger:   logger,
		location: location,
	}

	d.logger.Info("opening DB", slog.String("location", location))

	connString := fmt.Sprintf("%s?_pragma=journal_mode=WAL", location)

	thisDB, err = gorm.Open(sqlite.Open(connString), &gorm.Config{})
	if err != nil {
		return nil, err
	}

	d.db = thisDB
	return
}

func (d *DB) Migrate() (err error) {
	d.logger.Info("migrating DB", slog.String("location", d.location))
	return d.db.AutoMigrate(&Track{})
}

func (d *DB) Create(t *Track) (err error) {
	result := d.db.Create(t)
	if result.Error != nil {
		err = result.Error
	}
	return
}

func (d *DB) Upsert(t *Track) (err error) {
	var existingTrack Track
	try := d.db.Select("id", "location").Where("location = ?", t.Location).First(&existingTrack)
	if try.Error != nil {
		d.logger.Debug("could not find existing track", slog.String("location", t.Location), slog.Any("error", err))
	} else {
		d.logger.Info("found existing track", slog.String("location", t.Location), slog.Any("ID", existingTrack.ID))
		t.ID = existingTrack.ID
	}

	result := d.db.Save(t)
	if result.Error != nil {
		err = result.Error
	}
	return
}

func (d *DB) DeleteByLocation(location string) (err error) {
	result := d.db.Delete(&Track{}, d.db.Where("location = ?", location))
	if result.Error != nil {
		err = result.Error
	}
	return
}

func (d *DB) GetPaths() (paths []types.WalkPath, err error) {
	result := d.db.Select("location", "updated_at").Find(&Track{})
	if result.Error != nil {
		err = result.Error
		return
	}

	rows, err := result.Rows()
	if err != nil {
		return
	}

	defer rows.Close()

	for rows.Next() {
		var path string
		var mTime time.Time
		err = rows.Scan(&path, &mTime)
		if err != nil {
			return
		}
		paths = append(paths, types.WalkPath{Path: path, ModTime: mTime})
	}
	return
}

func (d *DB) FindDupes() (dupes map[string][]string, err error) {
	dupes = make(map[string][]string)

	dupeList := d.db.Select("checksum").Group("checksum").Having("count(location)>1").Find(&Track{})

	if dupeList.Error != nil {
		err = dupeList.Error
		return
	}

	flatList := d.db.Select("checksum, location").Where("checksum IN (?)", dupeList).Order("checksum asc").Find(&Track{})

	rows, err := flatList.Rows()
	if err != nil {
		return
	}

	defer rows.Close()

	for rows.Next() {
		var key, val string
		err = rows.Scan(&key, &val)
		if err != nil {
			return
		}
		dupes[key] = append(dupes[key], val)
	}

	return
}
