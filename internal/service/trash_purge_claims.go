package service

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"loom/internal/store"
)

type purgeClaims struct {
	paths, identities map[string]struct{}
}

// The caller holds the SQLite writer reservation through the check and unlink.
// Compare cleaned spellings and real file IDs: a Windows junction or short
// name can name an entry without matching even a case-insensitive path test.
func currentPurgeClaims(tx *sql.Tx) (*purgeClaims, error) {
	rows, err := tx.Query(`SELECT file_path FROM images
		UNION SELECT anchor_path FROM import_file_ownership WHERE anchor_path <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	claims := &purgeClaims{paths: map[string]struct{}{}, identities: map[string]struct{}{}}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		claims.paths[purgePathKey(path)] = struct{}{}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("cannot verify current asset path %q: %w", path, err)
		}
		if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			if err := claims.addIdentity(path, info); err != nil {
				return nil, err
			}
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("cannot verify current asset link %q: %w", path, err)
			}
			claims.paths[purgePathKey(resolved)] = struct{}{}
			resolvedInfo, err := os.Lstat(resolved)
			if err != nil {
				return nil, fmt.Errorf("cannot verify current asset link target %q: %w", path, err)
			}
			if resolvedInfo.Mode().IsRegular() {
				if err := claims.addIdentity(resolved, resolvedInfo); err != nil {
					return nil, err
				}
			}
		}
	}
	return claims, rows.Err()
}

func (claims *purgeClaims) addIdentity(path string, info os.FileInfo) error {
	identity := store.FileIdentityAt(path, info)
	if identity == "" {
		return fmt.Errorf("cannot verify ownership of current asset path %q", path)
	}
	claims.identities[identity] = struct{}{}
	return nil
}

func (claims *purgeClaims) reject(path, identity string) error {
	_, samePath := claims.paths[purgePathKey(path)]
	_, sameFile := claims.identities[identity]
	if samePath || sameFile {
		return fmt.Errorf("a current asset claims purge entry %q; leave it untouched", path)
	}
	return nil
}

func purgePathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
