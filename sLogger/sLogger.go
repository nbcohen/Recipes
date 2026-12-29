package sLogger

import (
	"fmt"
	"log/slog"
	"os"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	SLOG_JSON_LOGGER = 0
	SLOG_TEXT_LOGGER = 1
)

var GL *slog.Logger
var GL_File *slog.Logger
var defaultPgmString string

func SetDefaultPgmString(pstr string) {
	defaultPgmString = pstr
}

func InitializeLoggers() {
	GL = nil
	GL_File = nil
}

func CreaTeDefaultLogger(pgmStr string, loggerType int, showSourceFile bool) *slog.Logger {
	switch loggerType {
	case SLOG_JSON_LOGGER:
		handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{AddSource: showSourceFile})
		GL = slog.New(handler)
	case SLOG_TEXT_LOGGER:
		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{AddSource: showSourceFile})
		GL = slog.New(handler)
	}

	SetDefaultPgmString(pgmStr)
	slog.SetDefault(GL)

	return GL
}

func CreaTeFileLogger(pgmStr string, loggerType int, zRotateMaxAge int, zRotateMBSize int, zRotateNumBackup int, bRotateCompress bool, showSourceFile bool, fname string) *slog.Logger {
	flog := &lumberjack.Logger{
		Filename:   fname,
		MaxSize:    zRotateMBSize,
		MaxBackups: zRotateNumBackup,
		MaxAge:     zRotateMaxAge,
		Compress:   bRotateCompress,
		LocalTime:  false,
	}

	switch loggerType {
	case SLOG_JSON_LOGGER:
		handler := slog.NewJSONHandler(flog, &slog.HandlerOptions{AddSource: showSourceFile})
		GL_File = slog.New(handler)

	case SLOG_TEXT_LOGGER:
		handler := slog.NewTextHandler(flog, &slog.HandlerOptions{AddSource: showSourceFile})
		GL_File = slog.New(handler)

	}

	return GL_File
}

func SLogText(logLevel slog.Level, bToDefault bool, bToFile bool, msg string) {
	if GL_File == nil {
		bToFile = false // Protect against no file handle
	}

	switch logLevel {
	case slog.LevelDebug:
		if bToDefault {
			GL.Debug(msg, "msgSrc", defaultPgmString)
		}
		if bToFile {
			GL_File.Debug(msg, "msgSrc", defaultPgmString)
		}
	case slog.LevelInfo:
		if bToDefault {
			GL.Info(msg, "msgSrc", defaultPgmString)
		}
		if bToFile {
			GL_File.Info(msg, "msgSrc", defaultPgmString)
		}
	case slog.LevelWarn:
		if bToDefault {
			GL.Warn(msg, "msgSrc", defaultPgmString)
		}
		if bToFile {
			GL_File.Warn(msg, "msgSrc", defaultPgmString)
		}
	case slog.LevelError:
		if bToDefault {
			GL.Error(msg, "msgSrc", defaultPgmString)
		}
		if bToFile {
			GL_File.Error(msg, "msgSrc", defaultPgmString)
		}
	default:
		if bToDefault {
			GL.Info(msg, "msgSrc", defaultPgmString)
		}
		if bToFile {
			GL_File.Info(msg, "msgSrc", defaultPgmString)
		}
	}
}

func SLogPrintf(logLevel slog.Level, bToDefault bool, bToFile bool, format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	SLogText(logLevel, bToDefault, bToFile, msg)
}

func SLogAndExit(errStr string, bExit bool, exitCode int) {
	SLogText(slog.LevelError, true, true, errStr)
	if bExit {
		os.Exit(exitCode)
	}
}

func SLogGoError(errStr string, errMsg string) {
	SLogText(slog.LevelError, true, true, errStr)
	SLogText(slog.LevelError, true, true, errMsg)
}
