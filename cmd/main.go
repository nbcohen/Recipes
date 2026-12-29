package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/spf13/viper"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to the configuration file")
	flag.Parse()

	config, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load configuration: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Loaded configuration from %s\n", config.ConfigFileUsed())
}

func loadConfig(path string) (*viper.Viper, error) {
	config := viper.New()
	config.SetConfigFile(path)

	if err := config.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config file %q: %w", path, err)
	}

	return config, nil
}
