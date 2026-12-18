package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

func vaultListCommand(load func() (*config.Config, error)) *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List secret names without decrypting them", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := load()
			if err != nil {
				return err
			}
			mount, err := unlockedVault(cfg)
			if err != nil {
				return err
			}
			entries, err := listSecrets(filepath.Join(mount, "store"))
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No secrets yet.")
			}
			for _, entry := range entries {
				fmt.Fprintln(cmd.OutOrStdout(), entry)
			}
			return nil
		},
	}
}

func listSecrets(store string) ([]string, error) {
	info, err := os.Lstat(store)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("secret store must be a directory, not a symlink or file")
	}
	var entries []string
	err = filepath.WalkDir(store, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == store {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink inside secret store: %s", path)
		}
		if entry.IsDir() || !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".age") {
			return nil
		}
		name, err := filepath.Rel(store, path)
		if err != nil {
			return err
		}
		entries = append(entries, strings.TrimSuffix(name, ".age"))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(entries)
	return entries, nil
}
