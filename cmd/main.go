package main

import (
	"aikisoft/recipe/sLogger"
	"fmt"
	"log/slog"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/spf13/viper"
)

// var ctl_Recipes controllers.Ctl_Recipes
var DataRoot string
var dbHost string
var dbPort string
var dbUser string
var dbPassword string
var GL *slog.Logger
var GL_File *slog.Logger
var myRouter chi.Router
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

	DataRoot, ok := (viper.Get("data.rootdir")).(string)
	if ok != true {
		panic(fmt.Errorf("Fatal: Unable to find data root"))
	}

	dbHost, ok = (viper.Get("data.db.host")).(string)
	dbPort, ok = (viper.Get("data.db.port")).(string)
	dbUser, ok = (viper.Get("data.db.user")).(string)
	dbPassword, ok = (viper.Get("data.db.password")).(string)

	viper.AddConfigPath(DataRoot)
	viper.SetConfigName("public_config.properties")
	err = viper.ReadInConfig()
	if err != nil {
		panic(fmt.Errorf("Fatal: Unable to read public config file"))
	}
	rVersion, _ = (viper.Get("data.recipe.version")).(string)
	//csrfKey = (viper.Get("data.csrf.key")).(string)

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
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "Host    : %s", dbHost)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "Port    : %s", dbPort)
	sLogger.SLogPrintf(slog.LevelInfo, true, true, "User    : %s", dbUser)
	//sLogger.SLogPrintf(slog.LevelInfo, true, true, "Password: %s", dbPassword)
}

func main() {
	Init()
}

func loadConfig(path string) (*viper.Viper, error) {
	config := viper.New()
	config.SetConfigFile(path)

	if err := config.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config file %q: %w", path, err)
	}

	return config, nil
}
