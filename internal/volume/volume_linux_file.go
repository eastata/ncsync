//go:build linux

package volume

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func (f *File) Read(buffer []byte) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.Read(buffer)
		return err
	})
	return n, err
}

func (f *File) Write(buffer []byte) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.Write(buffer)
		return err
	})
	return n, err
}

func (f *File) ReadAt(buffer []byte, offset int64) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.ReadAt(buffer, offset)
		return err
	})
	return n, err
}

func (f *File) WriteAt(buffer []byte, offset int64) (int, error) {
	var n int
	err := f.withFile(func(file *os.File) error {
		var err error
		n, err = file.WriteAt(buffer, offset)
		return err
	})
	return n, err
}

func (f *File) Seek(offset int64, whence int) (int64, error) {
	var position int64
	err := f.withFile(func(file *os.File) error {
		var err error
		position, err = file.Seek(offset, whence)
		return err
	})
	return position, err
}

func (f *File) Sync() error {
	return f.withFile(func(file *os.File) error { return file.Sync() })
}

func (f *File) Truncate(size int64) error {
	return f.withFile(func(file *os.File) error { return file.Truncate(size) })
}

func (f *File) Stat() (os.FileInfo, error) {
	var info os.FileInfo
	err := f.withFile(func(file *os.File) error {
		var err error
		info, err = file.Stat()
		return err
	})
	return info, err
}

func (f *File) Identity() (ObjectID, error) {
	var identity ObjectID
	err := f.withFile(func(file *os.File) error {
		var stat unix.Stat_t
		if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
			return err
		}
		identity = ObjectID{Device: uint64(stat.Dev), Inode: stat.Ino}
		return nil
	})
	if err != nil {
		return ObjectID{}, fmt.Errorf("inspect guarded filesystem object identity: %w", err)
	}
	return identity, nil
}

func (f *File) Chmod(mode os.FileMode) error {
	return f.withFile(func(file *os.File) error { return file.Chmod(mode) })
}

func (f *File) Chtimes(atime, mtime time.Time) error {
	return f.withFile(func(file *os.File) error {
		times := []unix.Timeval{unix.NsecToTimeval(atime.UnixNano()), unix.NsecToTimeval(mtime.UnixNano())}
		return unix.Futimes(int(file.Fd()), times)
	})
}

func (f *File) ReadDir(n int) ([]os.DirEntry, error) {
	var entries []os.DirEntry
	err := f.withFile(func(file *os.File) error {
		var err error
		entries, err = file.ReadDir(n)
		return err
	})
	return entries, err
}

// ReadDirPage reads a bounded number of entries and returns the kernel directory
// cookie after the final returned name. Reopening the directory and seeking to
// this cookie avoids retaining an unbounded os.File readdir buffer.
func (f *File) ReadDirPage(cursor int64, limit int) (entries []DirectoryEntry, next int64, done bool, retErr error) {
	if cursor < 0 || limit < 1 || limit > 256 {
		return nil, cursor, false, errors.New("guarded directory cursor or page size is invalid")
	}
	err := f.withFile(func(file *os.File) error {
		if _, err := unix.Seek(int(file.Fd()), cursor, io.SeekStart); err != nil {
			return err
		}
		buffer := make([]byte, 32<<10)
		n, err := unix.Getdents(int(file.Fd()), buffer)
		if err != nil {
			return err
		}
		if n == 0 {
			done = true
			return nil
		}
		for offset := 0; offset < n && len(entries) < limit; {
			const headerSize = 19
			if n-offset < headerSize {
				return errors.New("filesystem returned a truncated directory entry")
			}
			record := buffer[offset:n]
			recordSize := int(binary.NativeEndian.Uint16(record[16:18]))
			if recordSize < headerSize || recordSize > len(record) {
				return errors.New("filesystem returned an invalid directory record length")
			}
			nameBytes := record[headerSize:recordSize]
			for index, value := range nameBytes {
				if value == 0 {
					nameBytes = nameBytes[:index]
					break
				}
			}
			cookie := int64(binary.NativeEndian.Uint64(record[8:16]))
			if cookie < 0 {
				return errors.New("filesystem returned a negative directory cookie")
			}
			entries = append(entries, DirectoryEntry{Name: string(nameBytes), Cookie: cookie})
			next = cookie
			offset += recordSize
		}
		return nil
	})
	if err != nil {
		return nil, cursor, false, fmt.Errorf("read guarded directory page: %w", err)
	}
	if len(entries) == 0 && !done {
		return nil, cursor, false, errors.New("guarded directory read made no progress")
	}
	return entries, next, done, nil
}

func (f *File) Name() string {
	if f == nil {
		return ""
	}
	return f.name
}

func (f *File) Close() error {
	if f == nil || f.guard == nil {
		return os.ErrInvalid
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if f.closed {
		return os.ErrClosed
	}
	f.closed = true
	delete(f.guard.files, f)
	return f.file.Close()
}

func (f *File) withFile(operation func(*os.File) error) error {
	if f == nil || f.guard == nil {
		return os.ErrInvalid
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return os.ErrClosed
	}
	g := f.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.validateSessionLocked(true); err != nil {
		return err
	}
	err := operation(f.file)
	accessErr := g.revokeOnAccessError(err)
	sessionErr := g.validateSessionLocked(true)
	// Preserve the exact io.Reader/ReaderAt EOF sentinel only when the session
	// remains valid. Wrapping EOF in errors.Join breaks callers such as io.Copy,
	// which require err == io.EOF to identify normal end-of-stream.
	if err == io.EOF && accessErr == io.EOF && sessionErr == nil {
		return io.EOF
	}
	return errors.Join(accessErr, sessionErr)
}
