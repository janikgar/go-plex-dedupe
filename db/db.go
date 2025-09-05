package db

import (
	"fmt"
	"log/slog"

	"github.com/glebarez/sqlite"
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

func (d *DB) DeleteByLocation(location string) (err error) {
	result := d.db.Delete(&Track{}, d.db.Where("location = ?", location))
	if result.Error != nil {
		err = result.Error
	}
	return
}

func (d *DB) GetPaths() (paths []string, err error) {
	result := d.db.Select("location").Find(&Track{})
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
		err = rows.Scan(&path)
		if err != nil {
			return
		}
		paths = append(paths, path)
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
