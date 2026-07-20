package config

import (
	"sync/atomic"
	"unsafe"

	"github.com/fsnotify/fsnotify"
	"go.uber.org/zap"
)

// Watcher watches a config file and hot-swaps the active Config pointer
// atomically on every successful reload. Callers read the current config
// with Watcher.Current() — they never hold a long-lived reference, so they
// always see the latest version.
type Watcher struct {
	path    string
	current unsafe.Pointer // *Config, swapped atomically
	log     *zap.Logger
	stop    chan struct{}
}

// NewWatcher creates a Watcher that starts watching immediately.
// The initial config must be loaded before creating the watcher.
func NewWatcher(path string, initial *Config, log *zap.Logger) (*Watcher, error) {
	w := &Watcher{
		path: path,
		log:  log,
		stop: make(chan struct{}),
	}
	atomic.StorePointer(&w.current, unsafe.Pointer(initial))

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := watcher.Add(path); err != nil {
		watcher.Close()
		return nil, err
	}

	go w.watch(watcher)
	return w, nil
}

// Current returns the active Config. Always fast — just an atomic pointer load.
func (w *Watcher) Current() *Config {
	return (*Config)(atomic.LoadPointer(&w.current))
}

// Stop shuts down the file watcher goroutine.
func (w *Watcher) Stop() {
	close(w.stop)
}

func (w *Watcher) watch(fw *fsnotify.Watcher) {
	defer fw.Close()

	for {
		select {
		case <-w.stop:
			return

		case event, ok := <-fw.Events:
			if !ok {
				return
			}
			// We only care about writes (including editor rename-on-save patterns).
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
				w.reload()
				// Re-add the path in case an editor did a rename-and-replace.
				_ = fw.Add(w.path)
			}

		case err, ok := <-fw.Errors:
			if !ok {
				return
			}
			w.log.Error("config watcher error", zap.Error(err))
		}
	}
}

func (w *Watcher) reload() {
	newCfg, err := Load(w.path)
	if err != nil {
		// Log and keep the previous config — never leave the gateway
		// in a broken state because of a bad YAML edit.
		w.log.Error("config reload failed — keeping previous config",
			zap.String("path", w.path),
			zap.Error(err),
		)
		return
	}

	atomic.StorePointer(&w.current, unsafe.Pointer(newCfg))
	w.log.Info("config reloaded successfully", zap.String("path", w.path))
}
