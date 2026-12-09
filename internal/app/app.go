package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/theopoc/runny/internal/cli"
	"github.com/theopoc/runny/internal/config"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/discovery"
	"github.com/theopoc/runny/internal/tui"
	"github.com/theopoc/runny/internal/tui/theme"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

var Version = "dev"

type Options struct {
	Args    []string
	WorkDir string
	HomeDir string
	Stdout  io.Writer
	Stderr  io.Writer
}

func Run(opts Options) int {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.WorkDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(opts.Stderr, err)
			return 1
		}
		opts.WorkDir = wd
	}
	if opts.HomeDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(opts.Stderr, err)
			return 1
		}
		opts.HomeDir = home
	}
	parsed, err := cli.Parse(opts.Args)
	if err != nil {
		fmt.Fprintln(opts.Stderr, err)
		return 2
	}
	if parsed.Version {
		fmt.Fprintf(opts.Stdout, "runny %s\n", Version)
		return 0
	}
	if parsed.Help {
		fmt.Fprint(opts.Stdout, helpText())
		return 0
	}
	cfg, err := config.Load(config.LoadOptions{
		HomeDir: opts.HomeDir,
		WorkDir: opts.WorkDir,
		Config:  parsed.Config,
		Flags:   flagOverrides(parsed),
	})
	if err != nil {
		fmt.Fprintln(opts.Stderr, err)
		return 2
	}
	if parsed.Command != "" {
		cfg.Command = parsed.Command
	}
	th, detectBackground := resolveTheme(cfg.Theme, opts.Stdout)
	if parsed.Showcase {
		if file, ok := opts.Stdout.(*os.File); ok && detectBackground && term.IsTerminal(file.Fd()) && !lipgloss.HasDarkBackground(os.Stdin, file) {
			th = theme.New(theme.Options{Mode: theme.Light, Profile: th.Profile, ASCII: !th.Unicode})
		}
		fmt.Fprintln(opts.Stdout, theme.Showcase(th, showcaseWidth(opts.Stdout)))
		return 0
	}
	targets, err := discovery.Discover(opts.WorkDir, resolveDiscoveryOptions(cfg, parsed))
	if err != nil {
		fmt.Fprintln(opts.Stderr, err)
		return 1
	}
	mode := core.ModeParallel
	if cfg.Serial {
		mode = core.ModeSerial
	}
	if err := tui.Run(tui.Options{
		Command:            cfg.Command,
		Targets:            targets,
		Mode:               mode,
		Workers:            cfg.Workers,
		FailFast:           cfg.FailFast,
		SaveLogs:           cfg.SaveLogs,
		DisableLogging:     cfg.DisableLogging,
		LogRoot:            filepath.Join(opts.WorkDir, ".runny", "runs"),
		CommandHistoryPath: filepath.Join(opts.HomeDir, ".runny", "history.jsonl"),
		FilterHistoryPath:  filepath.Join(opts.HomeDir, ".runny", "filters.jsonl"),
		RunHistoryPath:     filepath.Join(opts.WorkDir, ".runny", "history.jsonl"),
		Theme:              th,
		DetectBackground:   detectBackground,
	}); err != nil {
		fmt.Fprintln(opts.Stderr, err)
		return 1
	}
	return 0
}

func resolveDiscoveryOptions(cfg config.Config, parsed cli.Options) discovery.Options {
	depth := cfg.Depth
	if parsed.RecursiveSet && parsed.Depth == nil {
		depth = 1
		if parsed.Recursive {
			depth = 0
		}
	}
	return discovery.Options{
		Recursive:     cfg.Recursive || depth == 0 || depth > 1,
		Depth:         depth,
		IncludeHidden: cfg.IncludeHidden,
		Include:       cfg.Include,
		Exclude:       cfg.Exclude,
	}
}

func flagOverrides(parsed cli.Options) config.FlagOverrides {
	return config.FlagOverrides{
		Command:        strPtr(parsed.Command),
		Recursive:      boolPtrIfSet(parsed.Recursive, parsed.RecursiveSet),
		Depth:          parsed.Depth,
		IncludeHidden:  boolPtrIfSet(parsed.IncludeHidden, parsed.IncludeHiddenSet),
		Include:        parsed.Include,
		Exclude:        parsed.Exclude,
		Serial:         boolPtrIfSet(parsed.Serial, parsed.SerialSet),
		Workers:        parsed.Workers,
		FailFast:       boolPtrIfSet(parsed.FailFast, parsed.FailFastSet),
		SaveLogs:       boolPtrIfSet(parsed.SaveLogs, parsed.SaveLogsSet),
		DisableLogging: boolPtrIfSet(parsed.DisableLogging, parsed.DisableLoggingSet),
		Theme:          strPtrIfSet(parsed.Theme, parsed.ThemeSet),
	}
}

// resolveTheme builds the design system for an output. The color profile and
// glyph set come from the environment (NO_COLOR, TERM, COLORTERM, locale). A
// "dark" or "light" setting fixes the palette; "auto" starts dark and reports
// that the terminal background should be queried.
func resolveTheme(setting string, output io.Writer) (*theme.Theme, bool) {
	environ := os.Environ()
	mode, forced, _ := theme.ParseMode(setting)
	th := theme.New(theme.Options{
		Mode:    mode,
		Profile: theme.DetectProfile(output, environ),
		ASCII:   theme.DetectASCII(environ),
	})
	return th, !forced
}

// showcaseWidth is the terminal width clamped to the range the design system
// is specified for, or 80 when the output is not a terminal.
func showcaseWidth(output io.Writer) int {
	file, ok := output.(*os.File)
	if !ok {
		return 80
	}
	width, _, err := term.GetSize(file.Fd())
	if err != nil || width <= 0 {
		return 80
	}
	return min(max(width, theme.MinWidth), 120)
}

func strPtrIfSet(value string, set bool) *string {
	if !set {
		return nil
	}
	return &value
}

func strPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func boolPtrIfSet(value, set bool) *bool {
	if !set {
		return nil
	}
	return &value
}

func helpText() string {
	return `runny [flags] -- <command>

Flags:
  -c, --config FILE       config file
  -r, --recursive         discover recursively
  -d, --depth N           discovery depth, 0 unlimited, default 3
  -H, --include-hidden    include hidden directories
  -i, --include PATTERN   include directories
  -e, --exclude PATTERN   exclude directories
  -s, --serial            run serially
  -w, --workers N         max parallel tasks
  -f, --fail-fast         cancel queued work after first failure
  -L, --save-logs         persist logs
  -N, --disable-logging   disable log capture
      --theme MODE        color theme: auto, dark or light, default auto
      --showcase          print every TUI component and state, then exit
  -v, --version           print version
`
}
