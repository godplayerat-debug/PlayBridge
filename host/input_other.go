//go:build !windows

package main

import (
	"fmt"
	"sync"
)

// logInjector records events; used by tests on non-Windows hosts.
type logInjector struct {
	mu     sync.Mutex
	Events []string
}

var testInjector = &logInjector{}

func newInjector() Injector { return testInjector }

func (l *logInjector) add(s string)              { l.mu.Lock(); l.Events = append(l.Events, s); l.mu.Unlock() }
func (l *logInjector) MouseAbs(x, y uint16)      { l.add(fmt.Sprintf("abs %d %d", x, y)) }
func (l *logInjector) MouseRel(dx, dy int16)     { l.add(fmt.Sprintf("rel %d %d", dx, dy)) }
func (l *logInjector) Button(b uint8, down bool) { l.add(fmt.Sprintf("btn %d %v", b, down)) }
func (l *logInjector) Scroll(dy, dx int16)       { l.add(fmt.Sprintf("scroll %d %d", dy, dx)) }
func (l *logInjector) Key(vk uint16, down bool)  { l.add(fmt.Sprintf("key %d %v", vk, down)) }
func (l *logInjector) Text(s string)             { l.add("text " + s) }

func screenSize() (int, int) { return 1920, 1080 }
