package tui

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	runpkg "github.com/theopoc/runny/internal/run"
	"github.com/theopoc/runny/internal/tui/theme"
)

func Run(opts Options) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runProgram(ctx, opts)
}

func runProgram(ctx context.Context, opts Options) error {
	lifecycleCtx, cancelLifecycle := context.WithCancel(ctx)
	defer cancelLifecycle()
	opts.lifecycleCtx = lifecycleCtx
	var runtime *runpkg.Runtime
	if opts.startRun == nil {
		runtime = runpkg.NewLocal(runpkg.LocalOptions{
			CommandHistoryPath: opts.CommandHistoryPath,
			RunHistoryPath:     opts.RunHistoryPath,
			LogRoot:            opts.LogRoot,
		})
		opts.startRun = func(ctx context.Context, spec runpkg.Spec) (activeRun, error) {
			return runtime.Start(ctx, spec)
		}
	}
	if opts.Dir == "" {
		opts.Dir, _ = os.Getwd()
	}
	if opts.Theme == nil {
		environ := os.Environ()
		opts.Theme = theme.New(theme.Options{
			Profile: theme.DetectProfile(os.Stdout, environ),
			ASCII:   theme.DetectASCII(environ),
		})
		opts.DetectBackground = true
	}
	// The renderer and the theme must agree on the color profile, so the
	// profile the theme was resolved for is the one Bubble Tea downsamples to.
	programOptions := []tea.ProgramOption{
		tea.WithColorProfile(opts.Theme.Profile),
		tea.WithoutSignals(),
	}
	programOptions = append(programOptions, opts.programOptions...)
	program := tea.NewProgram(NewModel(opts), programOptions...)
	programDone := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			program.Send(shutdownMsg{})
		case <-programDone:
		}
	}()

	finalModel, err := program.Run()
	cancelLifecycle()
	close(programDone)
	<-shutdownDone
	if runtime != nil {
		runtime.CloseAndWait()
	}
	if final, ok := finalModel.(Model); ok {
		if save := final.saveFilterHistory(); save != nil {
			err = errors.Join(err, save().(filterHistorySavedMsg).err)
		}
	}
	return err
}
