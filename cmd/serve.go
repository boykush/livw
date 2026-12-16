package cmd

import (
	"github.com/boykush/livw/internal/server"
	"github.com/spf13/cobra"
)

var port int

func init() {
	serveCmd.Flags().IntVarP(&port, "port", "p", 3000, "port to listen on")
	serveCmd.Flags().StringVarP(&outDir, "out", "o", "dist", "output directory")
	rootCmd.AddCommand(serveCmd)
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Build the site, serve it, and reload it on every edit",
	Args:  cobra.NoArgs,
	RunE:  func(*cobra.Command, []string) error { return server.Serve(newBuilder(), port) },
}
