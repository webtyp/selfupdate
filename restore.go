package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Restore replaces the app's database with a plain .sql file in <Dir>/backups/
// (docs/diagrams/RESTORE_FLOW.md). If any step fails after dropping the database,
// it puts back the backup taken before starting once and returns ErrRestoreFailed.
// Example: err := selfupdate.Applier{Engine: eng, Dir: dir}.Restore(state, "backup.sql")
func (a Applier) Restore(s State, file string) error {
	targetPath, err := a.resolveBackupFile(file)
	if err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(a.Dir, fileApplyLock))
	if err != nil {
		return err
	}
	defer unlock()
	// Whoever held the lock may have switched the app: the database must fit the version that runs now.
	if now, err := LoadState(a.statePath()); err != nil {
		return err
	} else if now.Version != "" {
		s = now
	}
	backupPath, err := a.backupFile(s.Version)
	if err != nil {
		return err
	}
	if err := a.Engine.StopService(ServiceApp); err != nil {
		return err
	}
	db := databaseName(filepath.Base(a.Dir))
	if err := a.applyRestore(targetPath, db, s.Image); err != nil {
		rescueErr := a.rescueRestore(backupPath, db, s.Image)
		if rescueErr != nil {
			return errors.Join(ErrRestoreFailed, err, rescueErr)
		}
		return errors.Join(ErrRestoreFailed, err)
	}
	return nil
}

func (a Applier) resolveBackupFile(file string) (string, error) {
	if file == "" || filepath.Base(file) != file || !strings.HasSuffix(file, backupSuffix) {
		return "", ErrRestoreFileNotInBackups
	}
	path := filepath.Join(a.Dir, DirBackups, file)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", ErrRestoreFileNotInBackups
	}
	return path, nil
}

func (a Applier) applyRestore(sqlPath, db, image string) error {
	if err := a.loadDatabase(sqlPath, db, image); err != nil {
		return err
	}
	if !a.waitHealthy() {
		return ErrUnhealthy
	}
	return nil
}

func (a Applier) rescueRestore(backupPath, db, image string) error {
	return a.loadDatabase(backupPath, db, image)
}

func (a Applier) loadDatabase(sqlPath, db, image string) error {
	if err := a.Engine.RecreateEmptyDatabase(); err != nil {
		return err
	}
	f, err := os.Open(sqlPath)
	if err != nil {
		return err
	}
	loadErr := a.Engine.LoadSQL(f)
	closeErr := f.Close()
	if loadErr != nil {
		return loadErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := a.Engine.LoadSQL(strings.NewReader(AppUserGrantsSQL(db))); err != nil {
		return err
	}
	if image != "" {
		if err := a.Engine.Migrate(image); err != nil {
			return err
		}
		if err := a.Engine.Switch(image); err != nil {
			return err
		}
	}
	return nil
}
