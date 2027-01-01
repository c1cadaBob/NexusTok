package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/controller"
	"github.com/c1cadaBob/NexusTok/i18n"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/middleware"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/oauth"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	perfmetrics "github.com/c1cadaBob/NexusTok/pkg/perf_metrics"
	"github.com/c1cadaBob/NexusTok/relay"
	kitutil "github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
	"github.com/c1cadaBob/NexusTok/router"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/service/authz"
	_ "github.com/c1cadaBob/NexusTok/setting/performance_setting"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	_ "net/http/pprof"
)

//go:embed web/dist
var buildFS embed.FS

//go:embed web/dist/index.html
var indexPage []byte

// 未配置或非正数时关闭定时刷新，先校验分钟数再转换，避免溢出后无间隔轮询。
func channelBalanceInterval(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	minutes, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, err
	}
	if minutes <= 0 {
		return 0, nil
	}
	if minutes > math.MaxInt64/int64(time.Minute) {
		return 0, errors.New("刷新间隔超出支持范围")
	}
	return time.Duration(minutes) * time.Minute, nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "system-update-helper" {
		runSystemUpdateHelper()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		os.Exit(jsplugin.RunCLI(os.Args[2:], os.Stdout, os.Stderr))
	}
	startTime := time.Now()
	kitutil.SetLogging(common.SysLog, func(message string) {
		logger.LogError(nil, message)
	})
	kitutil.SetSystemErrorLogging(common.SysError)

	err := InitResources()
	if err != nil {
		common.FatalLog("failed to initialize resources: " + err.Error())
		return
	}

	common.SysLog("NexusTok " + common.Version + " started")
	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	if common.DebugEnabled {
		common.SysLog("running in debug mode")
	}

	kitutil.Debug.Store(common.DebugEnabled)

	defer func() {
		err := model.CloseDB()
		if err != nil {
			common.FatalLog("failed to close database: " + err.Error())
		}
	}()

	if common.RedisEnabled {
		// for compatibility with old versions
		common.MemoryCacheEnabled = true
	}
	if common.MemoryCacheEnabled {
		common.SysLog("memory cache enabled")
		common.SysLog(fmt.Sprintf("sync frequency: %d seconds", common.SyncFrequency))

		// Add panic recovery and retry for InitChannelCache
		func() {
			defer func() {
				if r := recover(); r != nil {
					service.SyncTopicLoadFailed(model.SyncTopicChannels)
					common.SysLog("启动时加载渠道缓存异常，尝试修复")
					// Retry once
					_, _, fixErr := model.FixAbility()
					if fixErr != nil {
						common.FatalLog(fmt.Sprintf("InitChannelCache failed: %s", fixErr.Error()))
					}
				}
			}()
			if err := model.ReloadChannelCache(); err != nil {
				service.SyncTopicLoadFailed(model.SyncTopicChannels)
				common.SysError("启动时加载渠道缓存失败，将重试")
			}
		}()

		go model.SyncChannelCache(common.SyncFrequency)
	} else if err := model.ReloadChannelCache(); err != nil {
		service.SyncTopicLoadFailed(model.SyncTopicChannels)
		common.SysError("启动时加载模型别名失败，将重试")
	}

	// Warm pricing after channel cache initialization so Advanced Custom
	// endpoint inference can read cached route settings on first request.
	if err := model.RefreshPricing(); err != nil {
		service.SyncTopicLoadFailed(model.SyncTopicModels)
		common.SysError("启动时加载模型定价与端点缓存失败，将重试")
	}

	// 热更新配置
	go model.SyncOptions(common.SyncFrequency)
	if err := controller.ReloadTaskPlugins(); err != nil {
		service.SyncTopicLoadFailed(model.SyncTopicPlugins)
	}
	go controller.SyncTaskPlugins()
	service.StartNodeSync(map[string]func() error{
		model.SyncTopicOptions: model.LoadOptionsFromDatabase,
		model.SyncTopicChannels: func() error {
			if err := model.ReloadChannelCache(); err != nil {
				return err
			}
			service.ResetProxyClientCache()
			return model.RefreshPricing()
		},
		model.SyncTopicAuthz:             authz.ReloadPolicy,
		model.SyncTopicPlugins:           controller.ReloadTaskPlugins,
		model.SyncTopicOAuthProviders:    oauth.LoadCustomProviders,
		model.SyncTopicModels:            model.RefreshPricing,
		model.SyncTopicSubscriptionPlans: model.PurgeLocalSubscriptionPlanCache,
	})

	// 周期性重载授权策略，保证多节点/多 master 部署下权限变更能传播到每个实例
	go authz.StartPolicySync(common.SyncFrequency)

	common.BatchUpdateEnabled = os.Getenv("BATCH_UPDATE_ENABLED") == "true"
	stopWriters := model.StartUsageWriters()

	balanceInterval, err := channelBalanceInterval(os.Getenv("CHANNEL_UPDATE_FREQUENCY"))
	if err != nil {
		common.FatalLog("解析 CHANNEL_UPDATE_FREQUENCY 失败 " + err.Error())
	}
	if balanceInterval > 0 {
		go controller.AutomaticallyUpdateChannels(balanceInterval)
	}

	// Codex credential auto-refresh check every 10 minutes, refresh when expires within 1 day
	service.StartCodexCredentialAutoRefreshTask()

	// Subscription quota reset task (daily/weekly/monthly/custom)
	service.StartSubscriptionQuotaResetTask()

	// Report this process as a system instance so the System Info page can show
	// all currently alive nodes in multi-instance deployments.
	service.StartSystemInstanceReporter()

	// Wire task polling adaptor factory (breaks service -> relay import cycle).
	// Must run before the system task runner starts: the async_task_poll handler
	// calls service.RunTaskPollingOnce, which needs this factory set.
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor {
		a := relay.GetTaskAdaptor(platform)
		if a == nil {
			return nil
		}
		return a
	}

	// Register the periodic channel test, upstream model update, and async task
	// polling (Midjourney / Suno / video) jobs as scheduled system tasks
	// (DB-lease dedup across masters + run history), then start the runner that
	// schedules and executes them. Master-only execution and the UpdateTask
	// switch are enforced inside the runner and each handler's Enabled().
	controller.RegisterScheduledSystemTasks()
	service.StartSystemTaskRunner()

	if os.Getenv("ENABLE_PPROF") == "true" {
		gopool.Go(func() {
			log.Println(http.ListenAndServe("0.0.0.0:8005", nil))
		})
		go common.Monitor()
		common.SysLog("pprof enabled")
	}

	err = common.StartPyroScope()
	if err != nil {
		common.SysError(fmt.Sprintf("start pyroscope error : %v", err))
	}

	// Initialize HTTP server
	server := gin.New()
	if err := middleware.ConfigureTrustedProxies(server); err != nil {
		common.FatalLog("failed to configure trusted proxies: " + err.Error())
		return
	}
	server.Use(middleware.RelayPanicRecover())
	// This will cause SSE not to work!!!
	//server.Use(gzip.Gzip(gzip.DefaultCompression))
	server.Use(middleware.RequestId())
	server.Use(middleware.Version())
	server.Use(middleware.I18n())
	middleware.SetUpLogger(server)
	InjectUmamiAnalytics()
	InjectGoogleAnalytics()

	// 设置路由
	router.SetRouter(server, router.WebAssets{
		BuildFS:   buildFS,
		IndexPage: indexPage,
	})
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}

	handlers := &httpAccountingDrain{handler: server}
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: handlers,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			return context.WithValue(ctx, httpConnectionContextKey{}, conn)
		},
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			common.FatalLog("failed to start HTTP server: " + err.Error())
		}
	}()

	time.Sleep(100 * time.Millisecond)

	common.LogStartupSuccess(startTime, port)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	common.SysLog(fmt.Sprintf("received signal: %v, shutting down...", sig))

	// SSE streams may run for minutes; give them time to finish before forced exit
	shutdownTimeout := time.Duration(common.GetEnvOrDefault("SHUTDOWN_TIMEOUT_SECONDS", 120)) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	tasksDone := service.StopSystemTaskRunner()
	if err := srv.Shutdown(ctx); err != nil {
		common.SysError(fmt.Sprintf("server forced to shutdown: %v", err))
		_ = srv.Close()
	}
	drain, cancelDrain := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelDrain()
	if err := handlers.Drain(drain); err != nil {
		common.SysError("请求结算未全部结束 " + err.Error())
	}
	select {
	case <-tasksDone:
	case <-drain.Done():
		common.SysError("后台任务未全部结束")
	}
	if err := controller.WaitForAccountEmails(ctx); err != nil {
		common.SysError("关闭服务时账号邮件仍在投递")
	}
	persist, cancelPersist := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelPersist()
	if err := stopWriters(persist); err != nil {
		common.SysError("退出时统计写回未完成 " + err.Error())
	}
	common.SysLog("server exited")
}

func InjectUmamiAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("UMAMI_WEBSITE_ID") != "" {
		umamiSiteID := os.Getenv("UMAMI_WEBSITE_ID")
		umamiScriptURL := os.Getenv("UMAMI_SCRIPT_URL")
		if umamiScriptURL == "" {
			umamiScriptURL = "https://analytics.umami.is/script.js"
		}
		analyticsInjectBuilder.WriteString("<script defer src=\"")
		analyticsInjectBuilder.WriteString(umamiScriptURL)
		analyticsInjectBuilder.WriteString("\" data-website-id=\"")
		analyticsInjectBuilder.WriteString(umamiSiteID)
		analyticsInjectBuilder.WriteString("\"></script>")
	}
	analyticsInjectBuilder.WriteString("<!--Umami c1cadaBob-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--umami-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

func InjectGoogleAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("GOOGLE_ANALYTICS_ID") != "" {
		gaID := os.Getenv("GOOGLE_ANALYTICS_ID")
		// Google Analytics 4 (gtag.js)
		analyticsInjectBuilder.WriteString("<script async src=\"https://www.googletagmanager.com/gtag/js?id=")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("\"></script>")
		analyticsInjectBuilder.WriteString("<script>")
		analyticsInjectBuilder.WriteString("window.dataLayer = window.dataLayer || [];")
		analyticsInjectBuilder.WriteString("function gtag(){dataLayer.push(arguments);}")
		analyticsInjectBuilder.WriteString("gtag('js', new Date());")
		analyticsInjectBuilder.WriteString("gtag('config', '")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("');")
		analyticsInjectBuilder.WriteString("</script>")
	}
	analyticsInjectBuilder.WriteString("<!--Google Analytics c1cadaBob-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--Google Analytics-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

// runSystemUpdateHelper 运行 Docker 自动更新 helper 子命令。
//
// helper 只初始化数据库和更新服务所需的最小配置，不启动 HTTP 服务、Redis、
// 系统任务 runner 或其它后台任务。主容器停止后，helper 使用同一份数据库和数据卷
// 写回任务终态。
func runSystemUpdateHelper() {
	os.Args = []string{os.Args[0]}
	_ = godotenv.Load(".env")
	common.InitEnv()
	logger.SetupLogger()
	ratio_setting.InitRatioSettings()
	service.InitHttpClient()
	defer service.CleanupSystemUpdateDockerHelper(context.Background())
	if err := model.InitDB(); err != nil {
		common.FatalLog("failed to initialize helper database: " + service.SystemUpdateErrorMessage(err))
		return
	}
	defer func() {
		if err := model.CloseDB(); err != nil {
			common.SysLog("failed to close helper database: " + err.Error())
		}
	}()
	if err := service.RunSystemUpdateDockerHelper(context.Background()); err != nil {
		common.FatalLog("Docker system update helper failed: " + service.SystemUpdateErrorMessage(err))
	}
}

func InitResources() error {
	// Initialize resources here if needed
	// This is a placeholder function for future resource initialization
	err := godotenv.Load(".env")
	if err != nil {
		if common.DebugEnabled {
			common.SysLog("No .env file found, using default environment variables. If needed, please create a .env file and set the relevant variables.")
		}
	}

	// 加载环境变量
	common.InitEnv()

	logger.SetupLogger()

	// Initialize model settings
	ratio_setting.InitRatioSettings()

	service.InitHttpClient()

	service.InitTokenEncoders()

	// Initialize SQL Database
	err = model.InitDB()
	if err != nil {
		common.FatalLog("failed to initialize database: " + err.Error())
		return err
	}
	service.ReadStartupSyncRevisions()
	if err = authz.Init(model.DB); err != nil {
		common.FatalLog("failed to initialize authorization: " + err.Error())
		return err
	}
	if common.IsMasterNode {
		model.BumpSyncTopic(model.SyncTopicAuthz)
	}
	if common.PasswordLoginEncryptionEnabled {
		if err = model.InitPasswordEncryption(); err != nil {
			common.FatalLog("failed to initialize password encryption: " + err.Error())
			return err
		}
	}

	model.CheckSetup()

	// Initialize options, should after model.InitDB()
	if common.IsMasterNode {
		if err := model.MigrateRetiredFrontendOptions(); err != nil {
			common.SysError("failed to migrate retired frontend options: " + err.Error())
		}
		if err := model.MigrateLegacyBrandOptions(); err != nil {
			common.SysError("failed to migrate legacy brand options: " + err.Error())
		}
	}
	if err := model.InitOptionMap(); err != nil {
		service.SyncTopicLoadFailed(model.SyncTopicOptions)
		common.SysError("启动时加载系统配置失败，将重试")
	}

	// 清理旧的磁盘缓存文件
	common.CleanupOldCacheFiles()

	// Initialize SQL Database
	err = model.InitLogDB()
	if err != nil {
		return err
	}

	// Initialize Redis
	err = common.InitRedisClient()
	if err != nil {
		return err
	}

	perfmetrics.Init()

	// 启动系统监控
	common.StartSystemMonitor()

	// Initialize i18n
	err = i18n.Init()
	if err != nil {
		common.SysError("failed to initialize i18n: " + err.Error())
		// Don't return error, i18n is not critical
	} else {
		common.SysLog("i18n initialized with languages: " + strings.Join(i18n.SupportedLanguages(), ", "))
	}
	// Register user language loader for lazy loading
	i18n.SetUserLangLoader(model.GetUserLanguage)

	// Load custom OAuth providers from database
	err = oauth.LoadCustomProviders()
	if err != nil {
		service.SyncTopicLoadFailed(model.SyncTopicOAuthProviders)
		common.SysError("启动时加载自定义 OAuth 配置失败，将重试")
		// Don't return error, custom OAuth is not critical
	}

	service.StartAuthArtifactCleanup()

	return nil
}

// 热更新测试注释

type httpConnectionContextKey struct{}

// HTTP 关闭后仍需等待请求结算，并主动关闭已经升级的连接。
type httpAccountingDrain struct {
	handler  http.Handler
	mu       sync.RWMutex
	active   sync.WaitGroup
	upgraded sync.Map
	done     chan struct{}
}

func (d *httpAccountingDrain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 先停止接收，再等待已有请求。
	d.mu.RLock()
	if d.done != nil {
		d.mu.RUnlock()
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	d.active.Add(1)
	defer d.active.Done()
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if conn, ok := r.Context().Value(httpConnectionContextKey{}).(net.Conn); ok {
			d.upgraded.Store(conn, struct{}{})
			defer d.upgraded.Delete(conn)
		}
	}
	d.mu.RUnlock()
	d.handler.ServeHTTP(w, r)
}

func (d *httpAccountingDrain) Drain(ctx context.Context) error {
	d.mu.Lock()
	if d.done == nil {
		d.done = make(chan struct{})
		go func() {
			d.upgraded.Range(func(key, _ any) bool {
				_ = key.(net.Conn).Close()
				return true
			})
			d.active.Wait()
			close(d.done)
		}()
	}
	done := d.done
	d.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
