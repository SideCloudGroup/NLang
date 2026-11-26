package app

import (
	"context"
	"errors"
	"os"

	"github.com/SideCloudGroup/NLang/app/api"
	"github.com/SideCloudGroup/NLang/app/service"
	"github.com/SideCloudGroup/NLang/internal/database"
	"github.com/micoya/gocraft/cdao"
	"github.com/micoya/gocraft/cdao/gormx"
	"github.com/micoya/gocraft/config"
	"go.uber.org/fx"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Module() fx.Option {
	return fx.Provide(postgresDB, service.NewDictionaryService, service.NewAuthService, api.NewDictionaryHandler, api.NewAuthHandler)
}

func postgresDB(dao *cdao.DAO, cfg *config.Config[struct{}]) (*gorm.DB, error) {
	if cfg.DAO == nil || cfg.DAO.Database["default"].Driver != "postgres" {
		return nil, errors.New("configure dao.database.default as postgres in config.yaml")
	}
	db := gormx.Must(dao)
	// GORM's default error logger can interpolate password hashes and session digests.
	db.Logger = db.Logger.LogMode(logger.Silent)
	return db, nil
}

func Initialize(lc fx.Lifecycle, db *gorm.DB, auth *service.AuthService) {
	lc.Append(fx.Hook{OnStart: func(ctx context.Context) error {
		if err := database.Migrate(ctx, db); err != nil {
			return err
		}
		return auth.Bootstrap(ctx, os.Getenv("NLANG_ADMIN_PASSWORD"))
	}})
}
