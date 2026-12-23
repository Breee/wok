package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Breee/wok/internal/config"
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

type toolSearch func(context.Context, string) ([]string, error)

func addCommand(dir func() string) *cobra.Command {
	root := &cobra.Command{Use: "add", Short: "Add a declared tool or APT package"}
	for _, kind := range []string{"tool", "package"} {
		kind := kind
		command := &cobra.Command{
			Use: kind + " [NAME]", Short: "Search and add a " + kind, Args: cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				query := ""
				if len(args) > 0 {
					query = args[0]
				}
				return addItem(cmd.Context(), dir(), kind, query, cmd.InOrStdin(), cmd.OutOrStdout(), searchUniget)
			},
		}
		root.AddCommand(command)
	}
	return root
}

func searchUniget(ctx context.Context, query string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "uniget", "--auto-update=false", "search", query, "--output", "json")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("uniget search: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var result struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return nil, fmt.Errorf("parse uniget search: %w", err)
	}
	names := make([]string, len(result.Tools))
	for i, tool := range result.Tools {
		names[i] = tool.Name
	}
	return names, nil
}

func addItem(ctx context.Context, dir, kind, query string, in io.Reader, out io.Writer, search toolSearch) error {
	reader := bufio.NewReader(in)
	var err error
	if query == "" {
		query, err = prompt(reader, out, "Tool name or search: ")
		if err != nil {
			return err
		}
	}
	name := query
	if kind == "tool" {
		names, err := search(ctx, query)
		if err != nil {
			return err
		}
		exact := false
		for _, candidate := range names {
			if candidate == query {
				exact = true
				break
			}
		}
		if !exact {
			if len(names) == 0 {
				return fmt.Errorf("no Uniget tools match %q", query)
			}
			fmt.Fprintln(out, "Uniget matches:")
			for i, candidate := range names {
				fmt.Fprintf(out, "  %d) %s\n", i+1, candidate)
			}
			answer, err := prompt(reader, out, "Select a tool (empty cancels): ")
			if err != nil {
				return err
			}
			if answer == "" {
				fmt.Fprintln(out, "Not saved.")
				return nil
			}
			var selected int
			if _, err := fmt.Sscanf(answer, "%d", &selected); err != nil || selected < 1 || selected > len(names) {
				return fmt.Errorf("invalid tool selection %q", answer)
			}
			name = names[selected-1]
		}
	}
	hooks := config.InstallHooks{}
	for _, phase := range []struct {
		name   string
		target *[]string
	}{{"beforeInstall", &hooks.BeforeInstall}, {"afterInstall", &hooks.AfterInstall}} {
		answer, err := prompt(reader, out, "Add "+phase.name+" hook? [y/N]: ")
		if err != nil {
			return err
		}
		if strings.EqualFold(answer, "y") {
			script, err := readHook(reader, out)
			if err != nil {
				return err
			}
			*phase.target = []string{script}
		}
	}
	path := dir + "/tools.yaml"
	field := "items"
	if kind == "package" {
		path = dir + "/packages.yaml"
		field = "packages"
	}
	before, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	after, err := appendItem(before, field, config.Tool{Name: name, Hooks: hooks})
	if err != nil {
		return err
	}
	snapshot, cleanup, err := configurationCopy(dir)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := os.WriteFile(filepath.Join(snapshot, filepath.Base(path)), after, 0600); err != nil {
		return err
	}
	if _, err := config.Load(snapshot); err != nil {
		return fmt.Errorf("not saved: %w", err)
	}
	fmt.Fprintf(out, "Add %s %q to %s? [y/N]: ", kind, name, path)
	answer, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(answer), "y") {
		fmt.Fprintln(out, "Not saved.")
		return nil
	}
	if err := saveResource(path, before, after); err != nil {
		return err
	}
	fmt.Fprintf(out, "Added %s. Review 'wok plan' before applying.\n", name)
	return nil
}

func prompt(reader *bufio.Reader, out io.Writer, message string) (string, error) {
	fmt.Fprint(out, message)
	answer, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(answer), nil
}

func readHook(reader *bufio.Reader, out io.Writer) (string, error) {
	fmt.Fprintln(out, "Enter a Bash script. Finish with a single '.' line:")
	var script strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		if strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r") == "." {
			break
		}
		script.WriteString(line)
	}
	value := strings.TrimSuffix(script.String(), "\n")
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, '\x00') {
		return "", fmt.Errorf("hook script must not be empty or contain NUL")
	}
	return value, nil
}

func setLiteralBlocks(node *yaml.Node) {
	if node.Kind == yaml.ScalarNode && strings.Contains(node.Value, "\n") {
		node.Style = yaml.LiteralStyle
	}
	for _, child := range node.Content {
		setLiteralBlocks(child)
	}
}

func appendItem(data []byte, field string, item config.Tool) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("resource must contain one YAML mapping")
	}
	mapping := document.Content[0]
	var spec *yaml.Node
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "spec" {
			spec = mapping.Content[i+1]
		}
	}
	if spec == nil || spec.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("resource has no spec mapping")
	}
	var items *yaml.Node
	for i := 0; i < len(spec.Content); i += 2 {
		if spec.Content[i].Value == field {
			items = spec.Content[i+1]
		}
	}
	if items == nil {
		key, value := &yaml.Node{Kind: yaml.ScalarNode, Value: field}, &yaml.Node{Kind: yaml.SequenceNode}
		spec.Content = append(spec.Content, key, value)
		items = value
	}
	if items.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s must be a list", field)
	}
	for _, existing := range items.Content {
		if existing.Kind == yaml.ScalarNode && existing.Value == item.Name {
			return nil, fmt.Errorf("%s is already declared", item.Name)
		}
		if existing.Kind == yaml.MappingNode {
			for i := 0; i < len(existing.Content); i += 2 {
				if existing.Content[i].Value == "name" && existing.Content[i+1].Value == item.Name {
					return nil, fmt.Errorf("%s is already declared", item.Name)
				}
			}
		}
	}
	var encoded *yaml.Node
	if len(item.Hooks.BeforeInstall) == 0 && len(item.Hooks.AfterInstall) == 0 {
		encoded = &yaml.Node{Kind: yaml.ScalarNode, Value: item.Name}
	} else {
		type plainTool config.Tool
		encoded = &yaml.Node{}
		if err := encoded.Encode(plainTool(item)); err != nil {
			return nil, err
		}
		if encoded.Kind == yaml.DocumentNode && len(encoded.Content) == 1 {
			encoded = encoded.Content[0]
		}
		setLiteralBlocks(encoded)
	}
	// Force block style so the appended entry is not squeezed into a flow list.
	items.Style &^= yaml.FlowStyle
	items.Content = append(items.Content, encoded)
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
