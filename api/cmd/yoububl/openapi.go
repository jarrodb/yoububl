package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/server"
)

func newOpenAPI() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "openapi",
		Short: "Write the OpenAPI document generated from the operation declarations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			doc, err := server.OpenAPI()
			if err != nil {
				return err
			}
			if out == "" || out == "-" {
				_, err = cmd.OutOrStdout().Write(doc)
				return err
			}
			if err := os.WriteFile(out, doc, 0o644); err != nil { //nolint:gosec // a committed document, not a secret
				return fmt.Errorf("openapi: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "output", "o", "-", "file to write, or - for stdout")
	return cmd
}
