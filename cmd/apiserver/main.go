package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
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
	if len(os.Args) != 3 || (os.Args[1] != "reset-password" && os.Args[1] != "derive-entry") {
		fmt.Fprintln(os.Stderr, "usage: nlang [reset-password <username> | derive-entry <entry-id>]")
		os.Exit(2)
	}
	if err := runMaintenance(base, os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runMaintenance(base fx.Option, action, argument string) error {
	var auth *service.AuthService
	var dictionary *service.DictionaryService
	command := fx.New(base, fx.Populate(&auth, &dictionary))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := command.Start(ctx); err != nil {
		return err
	}
	defer command.Stop(context.Background())
	if action == "derive-entry" {
		id, err := strconv.ParseInt(argument, 10, 64)
		if err != nil || id < 1 {
			return fmt.Errorf("词条 ID 应为正整数")
		}
		result, err := dictionary.ReconcileEntry(ctx, id)
		if err != nil {
			return err
		}
		fmt.Printf("词条 %d 补算完成，新增 %d 条短词。\n", id, len(result.Derived))
		return nil
	}
	password := os.Getenv("NLANG_ADMIN_PASSWORD")
	if password == "" {
		return fmt.Errorf("重置密码时请设置 NLANG_ADMIN_PASSWORD")
	}
	if err := auth.ResetPassword(ctx, argument, password); err != nil {
		return err
	}
	fmt.Println("管理员密码已重置，原会话已撤销。")
	return nil
}
