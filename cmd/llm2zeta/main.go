package main

import (
	"context"
	"net/url"
	"os"
	"time"

	"go.uber.org/zap"

	"github.com/zzqDeco/llm2zeta/internal/adapter/cli"
	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/config"
	"github.com/zzqDeco/llm2zeta/internal/infra/observability"
	"github.com/zzqDeco/llm2zeta/internal/infra/service"
	"github.com/zzqDeco/llm2zeta/internal/infra/upstream"
)

func main() {
	svcMgr := service.NewManager()
	hooks := cli.Hooks{
		Inspect:          inspectConfig,
		Serve:            runServe,
		Probe:            runProbe,
		ServiceInstall:   adaptServiceInstall(svcMgr),
		ServiceUninstall: adaptServiceUninstall(svcMgr),
		ServiceRestart:   adaptServiceRestart(svcMgr),
		ServiceStatus:    adaptServiceStatus(svcMgr),
	}
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr, hooks))
}

func adaptServiceInstall(mgr *service.Manager) func(context.Context, cli.ServiceInstallOptions) (cli.ServiceInstallResult, error) {
	return func(ctx context.Context, opts cli.ServiceInstallOptions) (cli.ServiceInstallResult, error) {
		res, err := mgr.Install(ctx, service.InstallOptions{
			OS:         opts.OS,
			BinaryPath: opts.BinaryPath,
			ConfigPath: opts.ConfigPath,
			Name:       opts.Name,
			DryRun:     opts.DryRun,
		})
		if err != nil {
			return cli.ServiceInstallResult{}, err
		}
		return cli.ServiceInstallResult{
			OS:          res.OS,
			ServiceName: res.ServiceName,
			UnitPath:    res.UnitPath,
			LogPath:     res.LogPath,
			BinaryPath:  res.BinaryPath,
			ConfigPath:  res.ConfigPath,
			Content:     res.Content,
			DryRun:      res.DryRun,
		}, nil
	}
}

func adaptServiceUninstall(mgr *service.Manager) func(context.Context, cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
	return func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
		res, err := mgr.Uninstall(ctx, service.ActionOptions{OS: opts.OS, Name: opts.Name})
		if err != nil {
			return cli.ServiceActionResult{}, err
		}
		return cli.ServiceActionResult{
			OS:          res.OS,
			ServiceName: res.ServiceName,
			UnitPath:    res.UnitPath,
			LogPath:     res.LogPath,
		}, nil
	}
}

func adaptServiceRestart(mgr *service.Manager) func(context.Context, cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
	return func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
		res, err := mgr.Restart(ctx, service.ActionOptions{OS: opts.OS, Name: opts.Name})
		if err != nil {
			return cli.ServiceActionResult{}, err
		}
		return cli.ServiceActionResult{
			OS:          res.OS,
			ServiceName: res.ServiceName,
			UnitPath:    res.UnitPath,
			LogPath:     res.LogPath,
		}, nil
	}
}

func adaptServiceStatus(mgr *service.Manager) func(context.Context, cli.ServiceActionOptions) (cli.ServiceStatusResult, error) {
	return func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceStatusResult, error) {
		res, err := mgr.Status(ctx, service.ActionOptions{OS: opts.OS, Name: opts.Name})
		if err != nil {
			return cli.ServiceStatusResult{}, err
		}
		return cli.ServiceStatusResult{
			OS:          res.OS,
			ServiceName: res.ServiceName,
			UnitPath:    res.UnitPath,
			LogPath:     res.LogPath,
			Installed:   res.Installed,
			Running:     res.Running,
			Detail:      res.Detail,
		}, nil
	}
}

func loadConfig(fv cli.FlagValues) (config.Config, error) {
	return config.Load(config.Overrides{
		ConfigFile:           fv.ConfigFile,
		ListenAddr:           fv.ListenAddr,
		InboundAPIKey:        fv.InboundAPIKey,
		Protocol:             fv.Protocol,
		UpstreamURL:          fv.UpstreamURL,
		Model:                fv.Model,
		ForceModel:           fv.ForceModel,
		APIKey:               fv.APIKey,
		AuthMode:             fv.AuthMode,
		AnthropicVersion:     fv.AnthropicVersion,
		SystemPromptFile:     fv.SystemPromptFile,
		DefaultMaxTokens:     fv.DefaultMaxTokens,
		MaxAllowedTokens:     fv.MaxAllowedTokens,
		Temperature:          fv.Temperature,
		DisableThinking:      fv.DisableThinking,
		ReasoningEffort:      fv.ReasoningEffort,
		UpstreamTimeout:      fv.UpstreamTimeout,
		MaxConcurrency:       fv.MaxConcurrency,
		MaxBodyBytes:         fv.MaxBodyBytes,
		DrainGrace:           fv.DrainGrace,
		AllowPrivateUpstream: fv.AllowPrivateUpstream,
		LogLevel:             fv.LogLevel,
		Environment:          fv.Environment,
		PprofAddr:            fv.PprofAddr,
	}, os.LookupEnv)
}

func inspectConfig(fv cli.FlagValues) (cli.RuntimeSummary, error) {
	cfg, err := loadConfig(fv)
	if err != nil {
		return cli.RuntimeSummary{}, err
	}
	u, _ := url.Parse(cfg.EndpointURL)
	var host, path string
	if u != nil {
		host = u.Host
		path = u.Path
	}
	return cli.RuntimeSummary{
		ConfigFile:           cfg.ConfigFile,
		ListenAddr:           cfg.ListenAddr,
		Protocol:             cfg.Protocol,
		EndpointHost:         host,
		EndpointPath:         path,
		Model:                cfg.Model,
		ForceModel:           cfg.ForceModel,
		HasUpstreamKey:       cfg.APIKey != "",
		HasInboundAuth:       cfg.InboundAPIKey != "",
		DisableThinking:      cfg.DisableThinking,
		ReasoningEffort:      cfg.ReasoningEffort,
		MaxTokens:            cfg.DefaultMaxTokens,
		UpstreamTimeout:      cfg.UpstreamTimeout,
		MaxConcurrency:       cfg.MaxConcurrency,
		AllowPrivateUpstream: cfg.AllowPrivateUpstream,
	}, nil
}

func buildService(cfg config.Config, obs *observability.Runtime) (*app.CompletionService, error) {
	var observer domain.Observer = domain.NoopObserver{}
	var propagator domain.TracePropagator = domain.NoopTracePropagator{}
	if obs != nil {
		observer = obs
		propagator = obs
	}

	upClient, err := upstream.NewClient(upstream.Config{
		Protocol:             cfg.Protocol,
		EndpointURL:          cfg.EndpointURL,
		APIKey:               cfg.APIKey,
		AuthMode:             cfg.AuthMode,
		AnthropicVersion:     cfg.AnthropicVersion,
		ExtraHeaders:         cfg.ExtraHeaders,
		AllowPrivateUpstream: cfg.AllowPrivateUpstream,
		MaxIdleConnsPerHost:  cfg.MaxConcurrency * 2,
		Observer:             observer,
		Propagator:           propagator,
	})
	if err != nil {
		return nil, err
	}

	return app.NewCompletionService(app.ServiceConfig{
		DefaultModel:       cfg.Model,
		ForceModel:         cfg.ForceModel,
		DefaultMaxTokens:   cfg.DefaultMaxTokens,
		MaxAllowedTokens:   cfg.MaxAllowedTokens,
		DefaultTemperature: cfg.Temperature,
		DisableThinking:    cfg.DisableThinking,
		ReasoningEffort:    cfg.ReasoningEffort,
		SystemPrompt:       cfg.SystemPrompt,
		UpstreamTimeout:    cfg.UpstreamTimeout,
		MaxConcurrency:     cfg.MaxConcurrency,
	}, upClient, observer, domain.SystemClock{}, nil)
}

func runServe(ctx context.Context, fv cli.FlagValues) error {
	cfg, err := loadConfig(fv)
	if err != nil {
		return err
	}

	obs := observability.New(observability.Config{
		Service:     "llm2zeta",
		Version:     cli.BuildVersion,
		SHA:         cli.BuildSHA,
		Environment: cfg.Environment,
		Level:       cfg.LogLevel,
	})
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		obs.Shutdown(shutCtx)
	}()

	stopPprof, _ := observability.StartLoopbackPprof(ctx, cfg.PprofAddr, obs)
	if stopPprof != nil {
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = stopPprof(shutCtx)
		}()
	}

	svc, err := buildService(cfg, obs)
	if err != nil {
		return err
	}

	handler := httpadapter.NewHandler(httpadapter.Config{
		InboundAPIKey: cfg.InboundAPIKey,
		MaxBodyBytes:  cfg.MaxBodyBytes,
		Version:       cli.BuildVersion,
		SHA:           cli.BuildSHA,
		Protocol:      cfg.Protocol,
		Model:         cfg.Model,
	}, svc, obs, obs)

	obs.LogLifecycle("service-initializing",
		zap.String("custom.listen", cfg.ListenAddr),
		zap.String("custom.upstream.protocol", string(cfg.Protocol)),
		zap.String("custom.model", cfg.Model),
		zap.Bool("custom.inbound_auth", cfg.InboundAPIKey != ""),
		zap.Bool("custom.allow_private_upstream", cfg.AllowPrivateUpstream),
		zap.Bool("custom.disable_thinking", cfg.DisableThinking),
	)

	srv := httpadapter.NewServer(cfg.ListenAddr, handler, cfg.DrainGrace, cfg.UpstreamTimeout+15*time.Second)
	err = srv.ListenAndServe(ctx)
	if err != nil {
		obs.LogLifecycleFailure("service-stopped", err)
		return err
	}
	obs.LogLifecycle("service-stopped")
	return nil
}

func runProbe(ctx context.Context, fv cli.FlagValues) (cli.ProbeOutput, error) {
	cfg, err := loadConfig(fv)
	if err != nil {
		return cli.ProbeOutput{}, err
	}
	svc, err := buildService(cfg, nil)
	if err != nil {
		return cli.ProbeOutput{}, err
	}

	samplePrompt := domain.FormatZeta1Prompt(
		"User edited calc.go:\n```diff\n@@ -1,3 +1,3 @@\n package calc\n-func Add(a, b int) int {}\n+func Add(a, b int) int {\n+\t\n+}\n```",
		"```calc.go\npackage calc\n\n<|editable_region_start|>\nfunc Add(a, b int) int {\n\treturn <|user_cursor_is_here|>\n}\n<|editable_region_end|>\n```",
	)

	start := time.Now()
	res, err := svc.Complete(ctx, domain.CompletionRequest{
		Model:     cfg.Model,
		Prompt:    samplePrompt,
		MaxTokens: 128,
		Stop: []string{
			domain.EditableRegionEndMarker,
			domain.EditableRegionEndMarker + "\n",
		},
	})
	if err != nil {
		return cli.ProbeOutput{}, err
	}
	return cli.ProbeOutput{
		Model:            res.Model,
		Duration:         time.Since(start),
		PromptTokens:     res.Usage.PromptTokens,
		CompletionTokens: res.Usage.CompletionTokens,
		CacheReadTokens:  res.Usage.CacheReadTokens,
		OutputPreview:    res.Text,
	}, nil
}
