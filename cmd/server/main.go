package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"aikisoft/recipe/cmd/server/controllers"
	"aikisoft/recipe/cmd/server/models"
	"aikisoft/recipe/sLogger"

	"github.com/go-chi/chi/v5"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/spf13/viper"
)

var DataRoot string
var dbHost string
var dbName string
var dbPort string
var dbUser string
var dbPassword string
var GL *slog.Logger
var GL_File *slog.Logger
var myRouter chi.Router
var rPort string
var rVersion string

func Init() {
	configLoc := "./resource/"
	viper.SetConfigType("env")
	viper.SetConfigName("config.properties")
	viper.AddConfigPath(configLoc)

	// Find and read the config file
	err := viper.ReadInConfig()

	// Handle errors
	if err != nil {
		panic(fmt.Errorf("Fatal: error config files: %w", err))
	}

	dataRoot, ok := (viper.Get("data.rootdir")).(string)
	if !ok {
		panic(fmt.Errorf("Fatal: Unable to find data root"))
	}
	DataRoot = dataRoot

	dbHost = strings.TrimSpace(viper.GetString("data.db.host"))
	dbPort = strings.TrimSpace(viper.GetString("data.db.port"))
	dbUser = strings.TrimSpace(viper.GetString("data.db.user"))
	dbPassword = strings.TrimSpace(viper.GetString("data.db.password"))

	viper.AddConfigPath(DataRoot)
	viper.SetConfigName("public_config.properties")
	err = viper.ReadInConfig()
	if err != nil {
		panic(fmt.Errorf("Fatal: Unable to read public config file"))
	}

	rVersion, ok = (viper.Get("data.recipe.version")).(string)
	rPort = strings.TrimSpace(viper.GetString("data.recipe.port"))
	if rPort == "" {
		rPort = "3001"
	}
	dbName = strings.TrimSpace(viper.GetString("data.db.name"))

	sLogger.InitializeLoggers()

	logFName := fmt.Sprintf("%s/Recipe.log", DataRoot)
	file, err := os.OpenFile(logFName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		panic(fmt.Errorf("Fatal: Failed to open log file"))
	}
	file.Close()

	GL = sLogger.CreaTeDefaultLogger("RL", sLogger.SLOG_TEXT_LOGGER, false)
	GL_File = sLogger.CreaTeFileLogger("RL", sLogger.SLOG_TEXT_LOGGER, 5, 20, 3, true, false, logFName)

	sLogger.SLogPrintf(slog.LevelInfo, true, true, "Recipe version: %s", rVersion)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "DB Host    : %s", dbHost)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "DB Port    : %s", dbPort)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "DB User    : %s", dbUser)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "Web Port   : %s", rPort)
	//sLogger.SLogPrintf(slog.LevelInfo, true, true, "Password: %s", dbPassword)
}

func main() {
	if err := run(); err != nil {
		sLogger.SLogPrintf(slog.LevelInfo, true, true, "Failed to start server: %v", err)
		fmt.Fprintf(os.Stderr, "start server: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	Init()

	secureCookies, err := secureCookiesFromEnv()
	if err != nil {
		return err
	}
	db, err := openUserDatabase()
	if err != nil {
		return err
	}
	defer db.Close()

	router, err := controllers.NewRouter(
		models.NewMySQLAccountStore(db),
		models.NewMySQLRecipeStore(db),
		secureCookies,
	)
	if err != nil {
		return fmt.Errorf("create router: %w", err)
	}
	myRouter = router

	address := net.JoinHostPort("", rPort)
	server := &http.Server{
		Addr:              address,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	sLogger.SLogPrintf(slog.LevelInfo, true, true, "Listen at: %v", address)

	if err := server.ListenAndServe(); err != nil {
		return fmt.Errorf("listen on %s: %w", address, err)
	}
	return nil
}

func openUserDatabase() (*sql.DB, error) {
	if dbHost == "" || dbUser == "" {
		return nil, fmt.Errorf("database host and user must be configured")
	}
	if dbPort == "" {
		dbPort = "3306"
	}

	if dbName == "" {
		dbName = "recipes"
	}
	config := mysqlDriver.Config{
		User:                 dbUser,
		Passwd:               dbPassword,
		Net:                  "tcp",
		Addr:                 net.JoinHostPort(dbHost, dbPort),
		DBName:               dbName,
		ParseTime:            true,
		Timeout:              5 * time.Second,
		AllowNativePasswords: true,
	}
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("open MySQL database: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, fmt.Errorf("connect to MySQL database: %w (close connection: %v)", err, closeErr)
		}
		return nil, fmt.Errorf("connect to MySQL database: %w", err)
	}
	return db, nil
}

func secureCookiesFromEnv() (bool, error) {
	value := strings.TrimSpace(os.Getenv("COOKIE_SECURE"))
	if value == "" {
		return false, nil
	}
	secure, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("parse COOKIE_SECURE: %w", err)
	}
	return secure, nil
}
