package localdb

import (
"database/sql"
"errors"
"net/url"
"os"
"path/filepath"
"strings"
_ "modernc.org/sqlite"
)

type DB struct { SQL *sql.DB; lock *os.File }

// The state directory must be private and on a local filesystem. The lock
// file is never removed: closing its handle (including process death) releases
// the OS lock without introducing an unlink/recreate race.
func Open(path string, initialize bool) (*DB, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute database path required")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	path = filepath.Join(parent, filepath.Base(path))
	lockPath := path + ".controller.lock"
	lock, err := AcquireLock(lockPath)
	if err != nil { return nil,err }
	ok := false
	defer func(){if !ok{_ = lock.Close()}}()
	if initialize {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("invalid database file")
	}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := u.Query()
	q.Set("mode", "rw")
	q.Add("_pragma", "busy_timeout(1000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(DELETE)")
	q.Add("_pragma", "synchronous(EXTRA)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var mode string
	var foreignKeys, synchronous, busy int
	if err = db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		return nil, err
	}
	if err = db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return nil, err
	}
	if err = db.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil {
		return nil, err
	}
	if err = db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		return nil, err
	}
	if mode != "delete" || foreignKeys != 1 || synchronous != 3 || busy != 1000 {
		return nil, errors.New("unexpected SQLite connection settings")
	}
	ok = true
	return &DB{SQL: db, lock: lock}, nil
}

func (s *DB) Close() error {
	return errors.Join(s.SQL.Close(), s.lock.Close())
}


// AcquireLock holds a cooperating process lifetime lock on a persistent file.
// Never remove the file while a process could still hold its lock.
func AcquireLock(path string)(*os.File,error){
	if info,err:=os.Lstat(path);err==nil{
		if !info.Mode().IsRegular(){return nil,errors.New("invalid lifetime lock file")}
	}else if !os.IsNotExist(err){return nil,err}
	f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600)
	if err!=nil{return nil,err}
	if err=lockFile(f);err!=nil{_ = f.Close();return nil,err}
	return f,nil
}
