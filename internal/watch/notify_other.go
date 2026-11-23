//go:build !linux

package watch

import "context"

// inotifyWatch: only Linux has inotify; Notify polls elsewhere.
func inotifyWatch(context.Context, Spec) (<-chan string, error) { return nil, errNoInotify }
