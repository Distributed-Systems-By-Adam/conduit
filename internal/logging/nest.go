// Package logging provides a NestJS-style colored slog handler so Conduit's
// Go logs match the Deno runtime log format in a single output stream.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// ContextKey is the slog attribute key whose value becomes the bracketed
// NestJS-style context tag (e.g. "[Gateway]"). Last value wins.
const ContextKey = "context"

const (
	colorReset   = "\x1b[0m"
	colorRed     = "\x1b[31m"
	colorGreen   = "\x1b[32m"
	colorYellow  = "\x1b[33m"
	colorMagenta = "\x1b[35m"
	colorDim     = "\x1b[90m"
)

const (
	appName         = "Conduit"
	defaultContext  = "Conduit"
	timestampLayout = "01/02/2006, 3:04:05 PM"
	levelWidth      = 5
)

// NestHandler renders slog records in a NestJS-like colored layout:
//
//	[Conduit] PID  - TIMESTAMP   LEVEL [Context] message key=value
type NestHandler struct {
	mutex    *sync.Mutex
	writer   io.Writer
	level    slog.Leveler
	attrs    []slog.Attr
	groups   []string
	useColor bool
	pid      int
}

// NewNestHandler builds a handler writing colored lines to writer. Coloring is
// disabled when the NO_COLOR environment variable is set.
func NewNestHandler(writer io.Writer, level slog.Leveler) *NestHandler {
	return &NestHandler{
		mutex:    &sync.Mutex{},
		writer:   writer,
		level:    level,
		useColor: os.Getenv("NO_COLOR") == "",
		pid:      os.Getpid(),
	}
}

// Enabled reports whether records at level should be emitted.
func (handler *NestHandler) Enabled(_ context.Context, level slog.Level) bool {
	minLevel := slog.LevelInfo
	if handler.level != nil {
		minLevel = handler.level.Level()
	}
	return level >= minLevel
}

// Handle formats and writes a single record.
func (handler *NestHandler) Handle(_ context.Context, record slog.Record) error {
	contextName, attrLine := handler.renderAttrs(record)
	line := handler.formatLine(record, contextName, attrLine)

	handler.mutex.Lock()
	defer handler.mutex.Unlock()
	_, err := io.WriteString(handler.writer, line)
	return err
}

// WithAttrs returns a handler that prepends the given attributes.
func (handler *NestHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := handler.clone()
	clone.attrs = append(clone.attrs, attrs...)
	return clone
}

// WithGroup returns a handler that namespaces subsequent attribute keys.
func (handler *NestHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return handler
	}
	clone := handler.clone()
	clone.groups = append(clone.groups, name)
	return clone
}

func (handler *NestHandler) clone() *NestHandler {
	attrs := make([]slog.Attr, len(handler.attrs))
	copy(attrs, handler.attrs)
	groups := make([]string, len(handler.groups))
	copy(groups, handler.groups)
	return &NestHandler{
		mutex:    handler.mutex,
		writer:   handler.writer,
		level:    handler.level,
		attrs:    attrs,
		groups:   groups,
		useColor: handler.useColor,
		pid:      handler.pid,
	}
}

func (handler *NestHandler) formatLine(record slog.Record, contextName, attrLine string) string {
	levelColor := colorForLevel(record.Level)

	var builder strings.Builder
	builder.WriteString(handler.colorize(fmt.Sprintf("[%s] %d  -", appName, handler.pid), levelColor))
	builder.WriteByte(' ')
	builder.WriteString(handler.colorize(record.Time.Format(timestampLayout), colorDim))
	builder.WriteByte(' ')
	builder.WriteString(handler.colorize(padLevel(record.Level), levelColor))
	builder.WriteByte(' ')
	builder.WriteString(handler.colorize("["+contextName+"]", colorYellow))
	builder.WriteByte(' ')
	builder.WriteString(handler.colorize(record.Message, levelColor))
	if attrLine != "" {
		builder.WriteByte(' ')
		builder.WriteString(handler.colorize(attrLine, colorDim))
	}
	builder.WriteByte('\n')
	return builder.String()
}

func (handler *NestHandler) renderAttrs(record slog.Record) (string, string) {
	contextName := defaultContext
	pairs := make([]string, 0, record.NumAttrs()+len(handler.attrs))

	collect := func(attr slog.Attr) {
		if attr.Key == ContextKey {
			contextName = attr.Value.String()
			return
		}
		pairs = append(pairs, handler.formatAttr(attr))
	}

	for _, attr := range handler.attrs {
		collect(attr)
	}
	record.Attrs(func(attr slog.Attr) bool {
		collect(attr)
		return true
	})

	return contextName, strings.Join(pairs, " ")
}

func (handler *NestHandler) formatAttr(attr slog.Attr) string {
	key := attr.Key
	if len(handler.groups) > 0 {
		key = strings.Join(handler.groups, ".") + "." + key
	}
	return key + "=" + attr.Value.String()
}

func (handler *NestHandler) colorize(text, color string) string {
	if !handler.useColor {
		return text
	}
	return color + text + colorReset
}

func padLevel(level slog.Level) string {
	label := levelLabel(level)
	if len(label) >= levelWidth {
		return label
	}
	return strings.Repeat(" ", levelWidth-len(label)) + label
}

func levelLabel(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "ERROR"
	case level >= slog.LevelWarn:
		return "WARN"
	case level >= slog.LevelInfo:
		return "LOG"
	default:
		return "DEBUG"
	}
}

func colorForLevel(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return colorRed
	case level >= slog.LevelWarn:
		return colorYellow
	case level >= slog.LevelInfo:
		return colorGreen
	default:
		return colorMagenta
	}
}
