package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"nssdvr/pkg/dvr"
)

// cliConfig mirrors the YAML config file structure.
type cliConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

var (
	host    string
	port    int
	user    string
	pass    string
	cfgFile string
)

func loadConfig() cliConfig {
	c := cliConfig{Port: 7000, Username: "admin", Password: "000000"}

	path := cfgFile
	if path == "" {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, ".nssdvr.yaml")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	yaml.Unmarshal(data, &c)
	return c
}

func newClient() *dvr.Client {
	cfg := dvr.Config{
		Host:     host,
		Port:     port,
		Username: user,
		Password: pass,
	}
	client, err := dvr.New(cfg)
	if err != nil {
		log.Fatalf("Error creating client: %v", err)
	}
	return client
}

var rootCmd = &cobra.Command{
	Use:   "nssdvr",
	Short: "NSS DVR client",
	Long:  "nssdvr is a command-line client for NSS NSD5000AHD-H (Raysharp PDR-M800) DVR devices.",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		c := loadConfig()
		// Only apply config defaults if flags weren't explicitly set
		if !cmd.Flags().Changed("host") && host == "" {
			host = c.Host
		}
		if !cmd.Flags().Changed("port") && port == 0 {
			port = c.Port
		}
		if !cmd.Flags().Changed("user") && user == "" {
			user = c.Username
		}
		if !cmd.Flags().Changed("pass") && pass == "" {
			pass = c.Password
		}
	},
}

// --- status ---

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show device status",
	Run: func(cmd *cobra.Command, args []string) {
		client := newClient()
		defer client.Close()

		s, err := client.Status()
		if err != nil {
			log.Fatalf("Status error: %v", err)
		}
		fmt.Printf("Serial:    %s\n", s.DeviceInfo.Serial)
		fmt.Printf("Firmware:  %s\n", s.DeviceInfo.Firmware)
		fmt.Printf("Channels:  %d\n", s.DeviceInfo.Channels)
		fmt.Printf("Recording: %v\n", s.Recording)
		fmt.Printf("Uptime:    %d s\n", s.Uptime)
	},
}

// --- live ---

var liveChannel int
var liveListen string

var liveCmd = &cobra.Command{
	Use:   "live",
	Short: "Start live video proxy",
	Run: func(cmd *cobra.Command, args []string) {
		client := newClient()
		defer client.Close()

		handler := client.LiveProxyHandler(liveChannel, dvr.StreamMain)
		fmt.Printf("Live proxy for channel %d on %s\n", liveChannel, liveListen)
		log.Fatal(http.ListenAndServe(liveListen, handler))
	},
}

// --- search ---

var searchChannel int
var searchStart string
var searchEnd string

var searchCmd = &cobra.Command{
	Use:   "search",
	Short: "Search recorded files",
	Run: func(cmd *cobra.Command, args []string) {
		client := newClient()
		defer client.Close()

		start, err := time.Parse(time.RFC3339, searchStart)
		if err != nil {
			log.Fatalf("Invalid --start time: %v", err)
		}

		// Calendar search for the day of --start (--channel and --end are unused).
		res, err := client.Search(context.Background(), start.Year(), int(start.Month()), start.Day(), 0)
		if err != nil {
			log.Fatalf("Search error: %v", err)
		}
		fmt.Printf("Storage: %v\nDays: %v\nHours: %v\nSpans: %v\n\nRaw:\n%s", res.Storage, res.Days, res.Hours, res.Spans, res.Raw)
	},
}

// --- ptz ---

var ptzChannel int
var ptzCommand string
var ptzSpeed int

var ptzCmd = &cobra.Command{
	Use:   "ptz",
	Short: "Send PTZ command",
	Run: func(cmd *cobra.Command, args []string) {
		if ptzCommand == "" {
			log.Fatal("--command is required (up, down, left, right, zoom_in, zoom_out, stop, preset_set, preset_go)")
		}

		client := newClient()
		defer client.Close()

		err := client.PTZ(ptzChannel, dvr.PTZCommand(ptzCommand), ptzSpeed)
		if err != nil {
			log.Fatalf("PTZ error: %v", err)
		}
		fmt.Printf("PTZ: channel %d, command %s, speed %d\n", ptzChannel, ptzCommand, ptzSpeed)
	},
}

// --- config ---

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show or create config file",
	Run: func(cmd *cobra.Command, args []string) {
		home, _ := os.UserHomeDir()
		path := filepath.Join(home, ".nssdvr.yaml")

		if _, err := os.Stat(path); err == nil {
			data, _ := os.ReadFile(path)
			fmt.Printf("Config file: %s\n\n%s", path, string(data))
			return
		}

		c := cliConfig{
			Host:     "192.168.1.100",
			Port:     7000,
			Username: "admin",
			Password: "000000",
		}
		data, _ := yaml.Marshal(c)
		if err := os.WriteFile(path, data, 0600); err != nil {
			log.Fatalf("Cannot write config: %v", err)
		}
		fmt.Printf("Created config: %s\n\n%s", path, string(data))
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&host, "host", "", "DVR IP address")
	rootCmd.PersistentFlags().IntVar(&port, "port", 0, "DVR port")
	rootCmd.PersistentFlags().StringVar(&user, "user", "", "Username")
	rootCmd.PersistentFlags().StringVar(&pass, "pass", "", "Password")
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "Config file (default: ~/.nssdvr.yaml)")

	liveCmd.Flags().IntVar(&liveChannel, "channel", 0, "Channel number (0-based)")
	liveCmd.Flags().StringVar(&liveListen, "listen", ":8888", "Local proxy listen address")

	searchCmd.Flags().IntVar(&searchChannel, "channel", 0, "Channel number (0-based)")
	searchCmd.Flags().StringVar(&searchStart, "start", "", "Start time (RFC3339)")
	searchCmd.Flags().StringVar(&searchEnd, "end", "", "End time (RFC3339)")


	ptzCmd.Flags().IntVar(&ptzChannel, "channel", 0, "Channel number (0-based)")
	ptzCmd.Flags().StringVar(&ptzCommand, "command", "", "PTZ command")
	ptzCmd.Flags().IntVar(&ptzSpeed, "speed", 5, "PTZ speed (1-10)")

	rootCmd.AddCommand(statusCmd, liveCmd, searchCmd, ptzCmd, configCmd)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
