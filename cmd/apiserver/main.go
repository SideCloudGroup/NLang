package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/SideCloudGroup/NLang/app"
	"github.com/SideCloudGroup/NLang/app/service"
	_ "github.com/micoya/gocraft/cdao/provider/database"
	"github.com/micoya/gocraft/cfx"
	"github.com/micoya/gocraft/config"
	"go.uber.org/fx"
)

func main() {
	base := fx.Options(
		fx.WithLogger(cfx.LoggerProvider),
		cfx.ProvideConfig[struct{}](config.WithEnvFile("")),
		cfx.ProvideLogger[struct{}](),
		cfx.ProvideDAO[struct{}](),
		app.Module(),
	)
	if len(os.Args) == 1 {
		fx.New(base, cfx.ProvideHTTPServer[struct{}](), fx.Invoke(app.Initialize), fx.Invoke(app.RegisterRoutes)).Run()
		return
	}
	if len(os.Args) != 3 || os.Args[1] != "reset-password" {
		fmt.Fprintln(os.Stderr, "usage: nlang [reset-password <username>]")
		os.Exit(2)
	}
	if err := resetPassword(base, os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("管理员密码已重置，原会话已撤销。")
}

func resetPassword(base fx.Option, username string) error {
	password := os.Getenv("NLANG_ADMIN_PASSWORD")
	if password == "" {
		return fmt.Errorf("重置密码时请设置 NLANG_ADMIN_PASSWORD")
	}
	var auth *service.AuthService
	command := fx.New(base, fx.Populate(&auth))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := command.Start(ctx); err != nil {
		return err
	}
	defer command.Stop(context.Background())
	return auth.ResetPassword(ctx, username, password)
}
