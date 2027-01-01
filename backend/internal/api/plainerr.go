package api

import (
	"errors"
	"io/fs"
	"log"
	"os"
)

// plainFileError logs a raw filesystem failure and returns plain words for the
// reply. Messages written for the owner by our own checks pass through unchanged.
func plainFileError(err error, fallback string) string {
	if err == nil {
		return ""
	}
	var pe *fs.PathError
	var le *os.LinkError
	var se *os.SyscallError
	if errors.As(err, &pe) || errors.As(err, &le) || errors.As(err, &se) {
		log.Printf("file operation failed: %v", err)
		return fallback
	}
	return err.Error()
}
