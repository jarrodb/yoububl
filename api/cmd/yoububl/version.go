package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/build"
	"github.com/jarrodb/yoububl/api/internal/render"
)

func newVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the build version, commit, and render version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "yoububl %s (commit %s, render %s)\n", build.Version(), build.Commit(), render.Version)
			return err
		},
	}
}
