package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(helloCmd)
}

var helloCmd = &cobra.Command{
	Use:   "hello",
	Short: "Smoke test — confirms the CLI is working",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("podcast-creator: ready.")
	},
}
