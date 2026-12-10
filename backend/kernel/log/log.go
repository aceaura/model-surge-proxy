package log

import (
	"fmt"
	"os"
	"sync"

	"github.com/aceaura/model-surge-proxy/backend/kernel/common/observable"

	log "github.com/sirupsen/logrus"
)

var (
	logCh  = make(chan Event)
	source = observable.NewObservable[Event](logCh)
	level  = INFO

	redactor = struct {
		sync.RWMutex
		fn func(string) string
	}{fn: func(text string) string { return text }}
)

func init() {
	log.SetOutput(os.Stdout)
	log.SetLevel(log.DebugLevel)
	log.SetFormatter(&log.TextFormatter{
		FullTimestamp:             true,
		TimestampFormat:           "2006-01-02T15:04:05.000000000Z07:00",
		EnvironmentOverrideColors: true,
	})
}

type Event struct {
	LogLevel LogLevel
	Payload  string
}

func (e *Event) Type() string {
	return e.LogLevel.String()
}

func Infoln(format string, v ...any) {
	event := newLog(INFO, format, v...)
	logCh <- event
	print(event)
}

func Warnln(format string, v ...any) {
	event := newLog(WARNING, format, v...)
	logCh <- event
	print(event)
}

func Errorln(format string, v ...any) {
	event := newLog(ERROR, format, v...)
	logCh <- event
	print(event)
}

func Debugln(format string, v ...any) {
	event := newLog(DEBUG, format, v...)
	logCh <- event
	print(event)
}

func Fatalln(format string, v ...any) {
	log.Fatal(redact(fmt.Sprintf(format, v...)))
}

// SetRedactor installs the process-wide log sanitizer. The fused engine sets
// this before applying configuration so both native output and subscribers see
// exactly the same redacted payload. Passing nil restores the identity function.
func SetRedactor(fn func(string) string) {
	if fn == nil {
		fn = func(text string) string { return text }
	}
	redactor.Lock()
	redactor.fn = fn
	redactor.Unlock()
}

func redact(text string) string {
	redactor.RLock()
	fn := redactor.fn
	redactor.RUnlock()
	return fn(text)
}

func Subscribe() observable.Subscription[Event] {
	sub, _ := source.Subscribe()
	return sub
}

func UnSubscribe(sub observable.Subscription[Event]) {
	source.UnSubscribe(sub)
}

func Level() LogLevel {
	return level
}

func SetLevel(newLevel LogLevel) {
	level = newLevel
}

func print(data Event) {
	if data.LogLevel < level {
		return
	}

	switch data.LogLevel {
	case INFO:
		log.Infoln(data.Payload)
	case WARNING:
		log.Warnln(data.Payload)
	case ERROR:
		log.Errorln(data.Payload)
	case DEBUG:
		log.Debugln(data.Payload)
	}
}

func newLog(logLevel LogLevel, format string, v ...any) Event {
	return Event{
		LogLevel: logLevel,
		Payload:  redact(fmt.Sprintf(format, v...)),
	}
}
