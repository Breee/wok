package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Breee/wok/internal/config"
	"github.com/Breee/wok/internal/try"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var errTryCancelled = errors.New("cancelled")

func tryCommand(dir func() string) *cobra.Command {
	base := func() (string, error) {
		cfg, err := config.Load(dir())
		if err != nil {
			return "", err
		}
		if cfg.Shell == nil || cfg.Shell.TryDirectory == "" {
			return "", fmt.Errorf("try is not configured: set Shell spec.tryDirectory")
		}
		return cfg.Shell.TryDirectory, nil
	}
	root := &cobra.Command{
		Use: "try [QUERY...]", Short: "Create or pick a dated experiment directory; prints its path",
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := base()
			if err != nil {
				return err
			}
			query := strings.Join(args, " ")
			now := time.Now()
			if len(args) == 1 && try.IsCloneURL(args[0]) {
				return printTry(cmd.OutOrStdout())(try.Clone(b, args[0], "", now))
			}
			entries, err := try.List(b)
			if err != nil {
				return err
			}
			ranked := try.Rank(entries, query, now)
			interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
			if !interactive {
				if len(ranked) > 0 && query != "" {
					_, err := fmt.Fprintln(cmd.OutOrStdout(), ranked[0].Path)
					return err
				}
				return printTry(cmd.OutOrStdout())(try.Create(b, query, now))
			}
			res, err := try.RunPicker(entries, query, now)
			if err != nil {
				return err
			}
			switch {
			case res.Cancelled:
				cmd.SilenceUsage, cmd.SilenceErrors = true, true
				return errTryCancelled
			case res.Create != "":
				return printTry(cmd.OutOrStdout())(try.Create(b, res.Create, now))
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), res.Chosen)
			return err
		},
	}
	root.AddCommand(&cobra.Command{
		Use: "clone URL [NAME]", Short: "Clone a git repository into a dated directory", Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := base()
			if err != nil {
				return err
			}
			name := ""
			if len(args) > 1 {
				name = args[1]
			}
			return printTry(cmd.OutOrStdout())(try.Clone(b, args[0], name, time.Now()))
		},
	})
	return root
}

func printTry(out io.Writer) func(string, error) error {
	return func(path string, err error) error {
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, path)
		return err
	}
}
