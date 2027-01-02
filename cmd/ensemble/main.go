// Command ensemble starts the control service or talks to it as an authenticated client.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/eoisa/ensemble/internal/dispatch"

	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/httpapi"
	"github.com/eoisa/ensemble/internal/providers"
	"github.com/eoisa/ensemble/internal/publication"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/servicelog"
	"github.com/eoisa/ensemble/internal/staging"
	"github.com/eoisa/ensemble/internal/ui"
	"github.com/eoisa/ensemble/internal/voice"
)

func env(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == sandbox.MatrixPipeArgument {
		if sandbox.MatrixChild() != nil {
			os.Exit(1)
		}
		return
	}
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	var step processStage
	if err := runCommand(ctx, os.Args[1:], net.Listen, &step); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "ensemble:", step.failure(os.Args[1:], err))
		os.Exit(1)
	}
}

// Keep long-running service diagnostics suitable for a shared log sink.
// Interactive commands still explain their validation failures locally.
type processStage string

func (step processStage) failure(args []string, err error) error {
	if len(args) > 0 {
		switch args[0] {
		case "init", "migrate", "sync", "recover", "clear-restore":
			if servicelog.DatabaseError(err) {
				return fmt.Errorf("%s failed during %s (%s)", args[0], step, servicelog.Cause(err))
			}
		case "serve", "worker", "probe", "check-isolation":
			return fmt.Errorf("%s failed during %s (%s)", args[0], step, servicelog.Cause(err))
		}
	}
	return err
}

func run(ctx context.Context, args []string) error {
	return runWithListener(ctx, args, net.Listen)
}

// A rehearsal can bind a private loopback socket even when the reviewed
// container listens on all interfaces in its own network namespace.
func runWithListener(ctx context.Context, args []string, listen func(string, string) (net.Listener, error)) error {
	return runCommand(ctx, args, listen, new(processStage))
}

func runCommand(ctx context.Context, args []string, listen func(string, string) (net.Listener, error), step *processStage) error {
	*step = "startup"
	path := env("ENSEMBLE_CONFIG", ".local/ensemble/config.json")
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Print(help)
		return nil
	}
	if _, staged := os.LookupEnv(staging.Environment); staged && args[0] != "serve" && args[0] != "worker" && args[0] != "probe" {
		return errors.New("a staged workload can only serve its assigned component or probe the API")
	}
	if raw, present := os.LookupEnv(staging.StartupEnvironment); present || args[0] == "check-isolation" {
		if len(args) != 1 || args[0] != "check-isolation" || !present {
			return errors.New("expected only the isolation init container")
		}
		for _, v := range os.Environ() {
			// The image sets an inert default path. No resources are mounted
			// in this container and this command never reads a policy.
			if v == "ENSEMBLE_CONFIG=/run/ensemble/config.json" {
				continue
			}
			if strings.HasPrefix(v, "ENSEMBLE_") && !strings.HasPrefix(v, staging.StartupEnvironment+"=") {
				return errors.New("unexpected application settings in isolation init container")
			}
		}
		started := time.Now()
		if err := staging.CheckIsolation(ctx, raw); err != nil {
			return err
		}
		fmt.Printf("Two isolation checks passed in %s\n", time.Since(started).Round(time.Millisecond))
		return nil
	}
	if args[0] == "tools" && len(args) > 1 {
		return toolExample(args[1:], os.Stdout)
	}
	if args[0] == "stage-capacity" {
		return stageCapacity(args[1:], os.Stdout)
	}
	if args[0] == "stage-review" {
		return reviewStages(args[1:], os.Stdout)
	}
	if args[0] == "stage" {
		return stage(path, args[1:], os.Stdout)
	}
	if args[0] == "login" || args[0] == "logout" {
		return terminalCommand(ctx, args)
	}
	if args[0] == "key-digest" {
		info, err := os.Stdin.Stat()
		if len(args) != 1 || err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("pipe a high-entropy model key to ensemble key-digest")
		}
		return keyDigest(os.Stdin, os.Stdout)
	}
	if args[0] == "retirement" {
		return retirement(ctx, args[1:], os.Stdout)
	}
	if args[0] == "db-access" {
		return databaseAccess(ctx, args[1:], os.Stdout)
	}
	if args[0] == "pilot-plan" || args[0] == "pilot-review" {
		return pilotCommand(ctx, path, args, os.Stdout)
	}
	if args[0] == "model-check" {
		return modelCheck(ctx, path, args[1:], os.Stdout)
	}
	if args[0] == "github-audit" {
		return githubReview(ctx, path, args[1:], os.Stdout, true)
	}
	if args[0] == "github-check" {
		return githubCheck(ctx, path, args[1:], os.Stdout)
	}
	if args[0] == "validate" {
		return validateDeployment(path, args[1:], os.Stdout)
	}
	if args[0] == "probe" {
		*step = "readiness probe"
		cfg, err := config.Read(path)
		if err != nil {
			return err
		}
		if err = checkStage(cfg, args[0]); err != nil {
			return err
		}
		return probe(ctx, cfg, env("ENSEMBLE_LISTEN", "127.0.0.1:7310"))
	}
	if args[0] == "corpus" && (len(args) < 2 || args[1] != "import") {
		return corpusCommand(ctx, args[1:], os.Stdout)
	}
	if args[0] == "trial-compare" {
		return trialCompare(ctx, args[1:], os.Stdout)
	}
	if args[0] == "trial-replay" {
		return trialReplay(ctx, args[1:], os.Stdout)
	}
	if args[0] == "outcomes" && len(args) > 1 && args[1] == "compare" {
		return compareFollowUp(args[2:], os.Stdout, time.Now())
	}
	if args[0] == "snapshot" {
		return snapshotCommand(ctx, args[1:], os.Stdout)
	}
	if args[0] == "evaluate" {
		return evaluate(ctx, args[1:], os.Stdout)
	}
	if args[0] == "responsiveness" && len(args) > 1 && args[1] == "compare" {
		return compareResponsiveness(args[2:], os.Stdout)
	}
	if args[0] == "capacity" {
		return measure(args[1:], os.Stdout)
	}
	restoring := args[0] == "recover" || args[0] == "clear-restore"
	if restoring && (len(args) != 2 || os.Getenv("ENSEMBLE_CONFIG") == "") {
		return errors.New("set ENSEMBLE_CONFIG and provide a recovery case or review file")
	}
	if !restoring && args[0] != "sync" && args[0] != "worker" && args[0] != "serve" && args[0] != "init" && args[0] != "migrate" {
		return client(ctx, path, args)
	}
	if restoring || args[0] == "sync" || args[0] == "init" || args[0] == "migrate" {
		*step = "database migration"
		admin := os.Getenv("ENSEMBLE_ADMIN_URL")
		if admin == "" {
			return errors.New("set ENSEMBLE_ADMIN_URL for migration")
		}
		if err := core.Migrate(ctx, admin); err != nil {
			return err
		}
		if args[0] == "migrate" {
			return nil
		}
		if args[0] == "init" && (os.Getenv("ENSEMBLE_CONFIG") == "" || os.Getenv("ENSEMBLE_TEST_NAMESPACE") != "") {
			if err := config.InitDemo(path, env("ENSEMBLE_ORIGIN", "http://127.0.0.1:7310")); err != nil {
				return err
			}
		}
	}
	*step = "configuration"
	cfg, err := config.Read(path)
	if err != nil {
		return err
	}
	*step = "deployment checks"
	if err = checkStage(cfg, args[0]); err != nil {
		return err
	}
	if len(cfg.Workspaces) == 1 && cfg.Workspaces[0].ProcessLogins != nil {
		if err := publication.ValidateDestinations(cfg); err != nil {
			return err
		}
	}
	*step = "database connection"
	conn := os.Getenv("ENSEMBLE_DATABASE_URL")
	if conn == "" {
		return errors.New("ENSEMBLE_DATABASE_URL is required")
	}
	store, err := core.Open(ctx, conn)
	if err != nil {
		if _, staged := os.LookupEnv(staging.Environment); staged {
			return errors.New("could not connect to the staged database or verify its permissions")
		}
		return err
	}
	defer store.Pool.Close()
	*step = "database access checks"
	deployments := cfg.Installation()
	if err := store.CheckPool(ctx, os.Getenv("ENSEMBLE_POOL_LOGIN"), deployments, args[0] == "serve" || args[0] == "worker"); err != nil {
		return err
	}
	if restoring {
		return restore(ctx, store, deployments, args)
	}
	if args[0] == "init" || args[0] == "sync" {
		for _, d := range deployments {
			if err := store.Configure(ctx, d, args[0] == "sync"); err != nil {
				return fmt.Errorf("%s/%s: %w", d.Tenant, d.Space, err)
			}
			fmt.Printf("Configured %s/%s.\n", d.Tenant, d.Space)
		}
		return nil
	}
	bound, err := store.Bind(ctx, deployments)
	if err != nil {
		return err
	}
	*step = "process configuration"
	return serve(ctx, cfg, bound, args[0] == "worker", listen, step)
}
func serve(ctx context.Context, cfg *config.Config, store *core.Store, workerOnly bool, listen func(string, string) (net.Listener, error), step *processStage) error {
	appCtx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	var checks evaluators
	defer func() { cancel(); background.Wait(); checks.Close() }()
	apiOnly, err := strconv.ParseBool(env("ENSEMBLE_API_ONLY", "false"))
	if err != nil || apiOnly && workerOnly {
		return errors.New("choose ENSEMBLE_API_ONLY=true with serve, or run worker separately")
	}
	if err = checkProcess(cfg, store.ProcessRole(), apiOnly, workerOnly); err != nil {
		return err
	}
	slots := 0
	if !apiOnly {
		slots, err = strconv.Atoi(env("ENSEMBLE_WORKERS", "8"))
		if err != nil || slots < 1 || slots > core.MaxPolicySlots {
			return errors.New("invalid worker process size")
		}
	}
	threads, err := matrixParallelism(cfg, workerOnly)
	if err != nil {
		return err
	}
	if slots > core.MaxPoolSlots && (!workerOnly || len(cfg.Workspaces) != 1 || !cfg.Workspaces[0].AllowsSlots(slots, threads)) {
		return errors.New("more than 512 slots requires a dedicated policy worker with one checker thread and sufficient workspace capacity")
	}
	pool, err := demoAssignmentPool(cfg, apiOnly, workerOnly)
	if err != nil {
		return err
	}
	*step = "checker setup"
	evaluatorSlots := slots
	if pool == core.OnDeviceTasks {
		evaluatorSlots = 0
	}
	if store.ProcessRole() != core.PublisherProcess {
		if err := checks.Open(ctx, cfg, evaluatorSlots, threads); err != nil {
			return err
		}
	} else if threads != 0 {
		return errors.New("publication processes do not execute matrix workloads")
	}
	var device *providers.Device
	if socket := os.Getenv("ENSEMBLE_DEVICE_SOCKET"); socket != "" {
		if !cfg.Demo || apiOnly || workerOnly || os.Getenv("ENSEMBLE_NATS_URL") != "" {
			return errors.New("the local model requires the combined loopback demo")
		}
		*step = "local model setup"
		device, err = providers.OpenDevice(ctx, socket, os.Getenv("ENSEMBLE_DEVICE_CHECKER"))
		if err != nil {
			return err
		}
		defer device.Close()
	}
	var engine *execution.Engine
	var appModel *appmodel.Broker
	if cfg.Desktop && !apiOnly && !workerOnly && store.HandlesTasks() {
		appModel = &appmodel.Broker{}
	}
	var wake func()
	if !apiOnly {
		engine = &execution.Engine{Store: store, Pool: pool, Scopes: cfg.Scopes(), Slots: slots, ReportWorkers: true, Signal: make(chan struct{}, 1), Hints: make(chan core.Scope, 128)}
		if cfg.Demo {
			engine.Delay, err = time.ParseDuration(env("ENSEMBLE_DEMO_DELAY", "1050ms"))
			if err != nil || engine.Delay < 0 || engine.Delay > 5*time.Second {
				return errors.New("invalid demo delay")
			}
		}
		if store.HandlesTasks() {
			if err = providers.Validate(cfg); err != nil {
				return err
			}
			if err := checks.prepareVerifiers(ctx, cfg, threads); err != nil {
				return err
			}
			gateway := &providers.Gateway{Config: cfg, Device: device, AppModel: appModel, Evaluators: checks.modules, Verifiers: checks.verifiers}
			if pool == core.OnDeviceTasks {
				gateway.ChoiceProfiles = checks.profiles
			}
			engine.Pricing = gateway.Price
			engine.Dispatch = gateway.Dispatch
		}
		if store.HandlesPublication() {
			if err = publication.Validate(cfg); err != nil {
				return err
			}
			publisher := &publication.Publisher{Config: cfg, Authorize: store.AuthorizeRelease}
			engine.Publish = publisher.Publish
		}
		wake = engine.Wake
	}
	var bridge *dispatch.Bridge
	if endpoint := os.Getenv("ENSEMBLE_NATS_URL"); endpoint != "" {
		*step = "queue setup"
		replicas, err := strconv.Atoi(env("ENSEMBLE_NATS_REPLICAS", "1"))
		if err != nil {
			return errors.New("invalid NATS replica count")
		}
		bridge, err = dispatch.New(dispatch.Config{URL: endpoint, Local: cfg.Demo, Credentials: os.Getenv("ENSEMBLE_NATS_CREDS"), Namespace: env("ENSEMBLE_NATS_NAMESPACE", "primary"), Group: workerGroup(store.ProcessRole()), Replicas: replicas}, store, cfg.Scopes(), wake)
		if err != nil {
			return err
		}
	}
	store.Wake = func(scope core.Scope) {
		if engine != nil {
			engine.Hint(scope)
		}
		if bridge != nil {
			bridge.Notify()
		}
	}
	start := func() {
		if bridge != nil {
			background.Go(func() { bridge.Run(appCtx) })
		}
		if engine != nil {
			background.Go(func() { engine.Run(appCtx) })
		}
	}
	if workerOnly {
		*step = "worker operation"
		start()
		slog.Info("ensemble worker ready", "slots", slots, "demo", cfg.Demo, "processRole", store.ProcessRole())
		if os.Getenv("ENSEMBLE_POOL_LOGIN") != "" {
			// Row policies are immediate for new statements. This liveness
			// check also drains a fenced worker instead of leaving it idle.
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
					if !checks.ready() {
						return errors.New("the isolated checker stopped")
					}
					poll, stop := context.WithTimeout(ctx, 3*time.Second)
					err := store.Ready(poll)
					stop()
					if errors.Is(err, core.ErrConfiguration) || errors.Is(err, core.ErrPoolLogin) {
						return core.ErrPoolLogin
					}
				}
			}
		}
		<-ctx.Done()
		return nil
	}
	*step = "API setup"
	api := &httpapi.Server{Store: store, Config: cfg, Evaluators: checks.profiles, Console: ui.Console(), DeviceBinding: device.Binding(), AppModel: appModel}
	if bin, model := os.Getenv("ENSEMBLE_VOICE_BIN"), os.Getenv("ENSEMBLE_VOICE_MODEL"); bin != "" || model != "" {
		transcribe, err := voice.LocalWhisper(bin, model)
		if err != nil {
			return err
		}
		api.Voice = &voice.Relay{Root: appCtx, Local: cfg.Demo, Transcribe: transcribe}
	}
	handler, err := api.Handler(appCtx)
	if err != nil {
		return err
	}
	u, _ := url.Parse(cfg.Origin)
	addr := env("ENSEMBLE_LISTEN", "127.0.0.1:7310")
	network := "tcp"
	if cfg.Demo {
		addr = u.Host
	}
	if cfg.Desktop {
		network = "unix"
		addr = os.Getenv("ENSEMBLE_DESKTOP_SOCKET")
		info, e := os.Stat(filepath.Dir(addr))
		if !filepath.IsAbs(addr) || e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return errors.New("desktop mode requires a Unix socket in a private directory")
		}
		// The SDK keeps this pipe open for the entire managed session. Exit
		// promptly on an unexpected parent exit as well as a normal shutdown.
		if os.Getenv("ENSEMBLE_PARENT_PIPE") == "1" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
		}
	}
	*step = "listener setup"
	listener, err := listen(network, addr)
	if err != nil {
		return err
	}
	*step = "HTTP service"
	srv := http.Server{Handler: handler, ErrorLog: servicelog.HTTPErrorLog(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second, WriteTimeout: 130 * time.Second, MaxHeaderBytes: 32768, BaseContext: func(net.Listener) context.Context { return appCtx }}
	start()
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	slog.Info("ensemble ready", "url", cfg.Origin, "demo", cfg.Demo, "workers", slots)
	select {
	case <-ctx.Done():
	case err = <-failed:
		cancel()
	}
	cancel()
	stop, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if e := srv.Shutdown(stop); e != nil {
		_ = srv.Close()
		err = e
	}
	return err
}
