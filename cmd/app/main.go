package main

import (
	"actual_helper/frontend"
	"actual_helper/internal/bootstrap"
	"actual_helper/internal/config"
	"actual_helper/internal/handlers"
	gxbankprov "actual_helper/internal/providers/gxbank"
	hlbprov "actual_helper/internal/providers/hlb"
	hsbccreditprov "actual_helper/internal/providers/hsbccredit"
	rytprov "actual_helper/internal/providers/ryt"
	tngprov "actual_helper/internal/providers/tng"
	uobcreditprov "actual_helper/internal/providers/uobcredit"
	"actual_helper/internal/ratelimit"
	"actual_helper/internal/services"
	"io/fs"
	"log"
	"log/slog"
	"os"

	"github.com/go-fuego/fuego"
)

func main() {
	if os.Getenv("LOG_LEVEL") == "debug" {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
	factories := map[string]bootstrap.ProviderFactory{
		"tng":        tngprov.New,
		"ryt":        rytprov.New,
		"hsbccredit": hsbccreditprov.New,
		"hlb":        hlbprov.New,
		"gxbank":     gxbankprov.New,
		"uobcredit":  uobcreditprov.New,
	}
	registry, loader, env := bootstrap.Init(factories)
	server := config.NewFuegoServer(env)

	convertService := services.NewConvertService(registry, loader, factories)
	handler := handlers.NewConvertHandler(convertService)
	fuego.Use(server, ratelimit.Middleware)
	handlers.RegisterConvertRoutes(server, handler)

	configHandler := handlers.NewConfigHandler(loader, env)
	handlers.RegisterConfigRoutes(server.Mux, ratelimit.Middleware(configHandler))

	dist, err := fs.Sub(frontend.FS, "dist")
	// embed.FS does not implement fs.SubFS, so fs.Sub never fails even when
	// the embedded stub has no dist/; stat the directory to detect that case.
	if _, statErr := fs.Stat(frontend.FS, "dist"); err != nil || statErr != nil {
		dist = nil
	}
	handlers.RegisterFrontendRoutes(server.Mux, dist)

	if err := server.Run(); err != nil {
		log.Fatal(err)
	}
}
