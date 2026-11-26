package main

import (
	"github.com/SideCloudGroup/NLang/app"
	_ "github.com/micoya/gocraft/cdao/provider/database"
	"github.com/micoya/gocraft/cfx"
	"github.com/micoya/gocraft/config"
	"go.uber.org/fx"
)

func main() {
	fx.New(
		fx.WithLogger(cfx.LoggerProvider),
		cfx.ProvideConfig[struct{}](config.WithEnvFile("")),
		cfx.ProvideLogger[struct{}](),
		cfx.ProvideDAO[struct{}](),
		cfx.ProvideHTTPServer[struct{}](),
		app.Module(),
		fx.Invoke(app.Initialize),
		fx.Invoke(app.RegisterRoutes),
	).Run()
}
