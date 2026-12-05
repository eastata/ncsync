package state

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
	sqlitevfs "modernc.org/sqlite/vfs"
)

const sqliteDatabaseName = "ncsync-index.sqlite"

type registeredVFS struct {
	name string
	fs   *sqlitevfs.FS
}

func registerIndexVFS(vfs *indexVFS) (*registeredVFS, error) {
	name, registered, err := sqlitevfs.Register(vfs)
	if err != nil {
		return nil, err
	}
	return &registeredVFS{name: name, fs: registered}, nil
}

func (r *registeredVFS) Close() error {
	if r == nil || r.fs == nil {
		return nil
	}
	return r.fs.Close()
}

func openSQLite(vfsName, databaseName string, cacheKiB int, confined *indexVFS, readOnly bool) (*sql.DB, error) {
	query := url.Values{}
	query.Set("vfs", vfsName)
	if readOnly {
		query.Set("mode", "ro")
	}
	query.Set("_defensive", "1")
	query.Set("_pragma", fmt.Sprintf("cache_size=-%d", cacheKiB))
	query.Add("_pragma", "mmap_size=0")
	dsn := "file:" + databaseName + "?" + query.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		return nil, errors.Join(err, confined.drainErrors(), db.Close())
	}
	return db, nil
}

type indexVFS struct {
	storage  storageAccess
	readOnly bool
	mu       sync.Mutex
	closeErr error
}

func newIndexVFS(storage storageAccess) *indexVFS { return &indexVFS{storage: storage} }

func (v *indexVFS) recordCloseError(err error) {
	if err == nil {
		return
	}
	v.mu.Lock()
	v.closeErr = errors.Join(v.closeErr, err)
	v.mu.Unlock()
}

func (v *indexVFS) drainErrors() error {
	v.mu.Lock()
	err := v.closeErr
	v.closeErr = nil
	v.mu.Unlock()
	return err
}

func (v *indexVFS) FullPathname(name string) (string, error) {
	base := filepath.Base(name)
	if !validSQLiteName(base) {
		err := fmt.Errorf("SQLite database name is outside the confined repository: %q", name)
		v.recordCloseError(err)
		return "", err
	}
	return base, nil
}

func (v *indexVFS) Open(name string, flags sqlitevfs.OpenFlag) (sqlitevfs.File, sqlitevfs.OpenFlag, error) {
	relative, err := sqliteRelativeName(name)
	if err != nil {
		v.recordCloseError(fmt.Errorf("confine SQLite open name: %w", err))
		return nil, 0, err
	}
	openFlags := 0
	if v.readOnly && (flags&sqlitevfs.OpenReadOnly == 0 || flags&sqlitevfs.OpenCreate != 0 || flags&sqlitevfs.OpenExclusive != 0) {
		return nil, 0, errors.New("inspection SQLite VFS refuses writable or creating opens")
	}
	if flags&sqlitevfs.OpenReadOnly != 0 {
		openFlags |= os.O_RDONLY
	} else if flags&sqlitevfs.OpenReadWrite != 0 {
		openFlags |= os.O_RDWR
	} else {
		return nil, 0, errors.New("SQLite requested a file without read access")
	}
	if flags&sqlitevfs.OpenCreate != 0 {
		openFlags |= os.O_CREATE
	}
	if flags&sqlitevfs.OpenExclusive != 0 {
		openFlags |= os.O_EXCL
	}
	file, err := v.storage.openFile(relative, openFlags, 0o600)
	if err != nil {
		v.recordCloseError(fmt.Errorf("open confined SQLite file %q: %w", relative, err))
		return nil, 0, err
	}
	if flags&sqlitevfs.OpenCreate != 0 {
		if err := v.storage.syncDirectory("control"); err != nil {
			v.recordCloseError(fmt.Errorf("sync SQLite file namespace: %w", err))
			return nil, 0, errors.Join(fmt.Errorf("sync control directory after SQLite file creation: %w", err), file.Close())
		}
	}
	actual := sqlitevfs.OpenReadWrite
	if flags&sqlitevfs.OpenReadOnly != 0 {
		actual = sqlitevfs.OpenReadOnly
	}
	return &indexFile{file: file, owner: v, readOnly: v.readOnly}, actual, nil
}

func sqliteRelativeName(name string) (string, error) {
	base := filepath.Base(name)
	for _, databaseName := range sqliteDatabaseNames() {
		fileName := strings.TrimPrefix(databaseName, "ncsync-")
		if base == databaseName {
			return "control/" + fileName, nil
		}
		if strings.HasPrefix(base, databaseName+"-") {
			suffix := strings.TrimPrefix(base, databaseName)
			if suffix == "-journal" || suffix == "-wal" || suffix == "-shm" || (strings.HasPrefix(suffix, "-mj") && len(suffix) == 12) {
				return "control/" + fileName + suffix, nil
			}
		}
	}
	return "", fmt.Errorf("SQLite sidecar name is outside the confined repository: %q", name)
}

func (v *indexVFS) Delete(name string, syncDir bool) error {
	if v.readOnly {
		return errors.New("inspection SQLite VFS refuses deletion")
	}
	relative, err := sqliteRelativeName(name)
	if err != nil {
		v.recordCloseError(fmt.Errorf("confine SQLite delete name: %w", err))
		return err
	}
	if err := v.storage.remove(relative); err != nil {
		v.recordCloseError(fmt.Errorf("remove confined SQLite file %q: %w", relative, err))
		return err
	}
	if syncDir {
		err := v.storage.syncDirectory("control")
		v.recordCloseError(err)
		return err
	}
	return nil
}

func (v *indexVFS) Access(name string, flags sqlitevfs.AccessFlag) (bool, error) {
	if v.readOnly && flags == sqlitevfs.AccessReadWrite {
		return false, nil
	}
	relative, err := sqliteRelativeName(name)
	if err != nil {
		v.recordCloseError(fmt.Errorf("confine SQLite access name: %w", err))
		return false, err
	}
	openFlags := os.O_RDONLY
	if flags == sqlitevfs.AccessReadWrite {
		openFlags = os.O_RDWR
	}
	file, err := v.storage.openFile(relative, openFlags, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		v.recordCloseError(fmt.Errorf("access confined SQLite file %q: %w", relative, err))
		return false, err
	}
	err = file.Close()
	v.recordCloseError(err)
	return true, err
}

type indexFile struct {
	file     storageFile
	owner    *indexVFS
	readOnly bool
}

func (f *indexFile) ReadAt(p []byte, off int64) (int, error) {
	n, err := f.file.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) {
		f.owner.recordCloseError(err)
	}
	return n, err
}

func (f *indexFile) WriteAt(p []byte, off int64) (int, error) {
	if f.readOnly {
		return 0, errors.New("inspection SQLite file is read-only")
	}
	n, err := f.file.WriteAt(p, off)
	f.owner.recordCloseError(err)
	return n, err
}

func (f *indexFile) Truncate(size int64) error {
	if f.readOnly {
		return errors.New("inspection SQLite file is read-only")
	}
	err := f.file.Truncate(size)
	f.owner.recordCloseError(err)
	return err
}

func (f *indexFile) Sync(sqlitevfs.SyncFlag) error {
	if f.readOnly {
		return errors.New("inspection SQLite file is read-only")
	}
	if err := f.file.Sync(); err != nil {
		f.owner.recordCloseError(err)
		return err
	}
	err := f.owner.storage.syncDirectory("control")
	f.owner.recordCloseError(err)
	return err
}

func (f *indexFile) Size() (int64, error) {
	info, err := f.file.Stat()
	if err != nil {
		f.owner.recordCloseError(err)
		return 0, err
	}
	return info.Size(), nil
}

func (f *indexFile) Close() error {
	err := f.file.Close()
	f.owner.recordCloseError(err)
	return err
}

var _ sqlitevfs.VFS = (*indexVFS)(nil)
var _ sqlitevfs.File = (*indexFile)(nil)
var _ io.ReaderAt = (*indexFile)(nil)
var _ io.WriterAt = (*indexFile)(nil)
