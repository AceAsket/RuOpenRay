package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxGeoDataBytes = 64 << 20

// Validate protobuf framing without copying every category into a second buffer.
// Native Xray validation below checks the referenced categories and semantics.
func validateGeoData(body []byte) error {
	if len(body) == 0 || len(body) > maxGeoDataBytes {
		return fmt.Errorf("DAT должен иметь размер от 1 байта до 64 МиБ")
	}
	count := 0
	for pos := 0; pos < len(body); {
		field, wire, ok := geoReadTag(body, &pos)
		if !ok || field != 1 || wire != 2 {
			return fmt.Errorf("Некорректный формат DAT")
		}
		entry, ok := geoReadBytes(body, &pos)
		if !ok {
			return fmt.Errorf("DAT обрезан")
		}
		code := ""
		for offset := 0; offset < len(entry); {
			key, kind, ok := geoReadTag(entry, &offset)
			if !ok {
				return fmt.Errorf("Повреждена категория DAT")
			}
			if key == 1 && kind == 2 {
				code, ok = geoReadString(entry, &offset)
			} else {
				ok = geoSkipField(entry, &offset, kind)
			}
			if !ok {
				return fmt.Errorf("Повреждены данные DAT")
			}
		}
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("В категории DAT нет кода")
		}
		count++
	}
	if count == 0 {
		return fmt.Errorf("DAT не содержит категорий")
	}
	return nil
}

type geoStreamReader struct {
	br        *bufio.Reader
	remaining int64
}

func (r *geoStreamReader) ReadByte() (byte, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	b, err := r.br.ReadByte()
	if err != nil {
		return 0, err
	}
	r.remaining--
	return b, nil
}

func (r *geoStreamReader) discard(n int64) error {
	if n < 0 || n > r.remaining {
		return io.ErrUnexpectedEOF
	}
	if n == 0 {
		return nil
	}
	copied, err := io.CopyN(io.Discard, r.br, n)
	r.remaining -= copied
	if err != nil {
		return err
	}
	if copied != n {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (r *geoStreamReader) readExact(n int64) ([]byte, error) {
	if n < 0 || n > r.remaining {
		return nil, io.ErrUnexpectedEOF
	}
	buf := make([]byte, n)
	read, err := io.ReadFull(r.br, buf)
	r.remaining -= int64(read)
	if err != nil {
		return nil, err
	}
	return buf, nil
}

// Stream-validate DAT protobuf framing in O(1) memory for low-RAM OpenWrt routers.
func validateGeoDataFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxGeoDataBytes {
		return fmt.Errorf("DAT должен иметь размер от 1 байта до 64 МиБ")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	outer := &geoStreamReader{br: bufio.NewReaderSize(f, 32*1024), remaining: info.Size()}
	count := 0
	for outer.remaining > 0 {
		tag, err := binary.ReadUvarint(outer)
		if err != nil || int(tag>>3) != 1 || int(tag&7) != 2 {
			return fmt.Errorf("Некорректный формат DAT")
		}
		length, err := binary.ReadUvarint(outer)
		if err != nil || length > uint64(outer.remaining) {
			return fmt.Errorf("DAT обрезан")
		}
		entry := &geoStreamReader{br: outer.br, remaining: int64(length)}
		outer.remaining -= int64(length)
		code := ""
		for entry.remaining > 0 {
			innerTag, err := binary.ReadUvarint(entry)
			if err != nil {
				return fmt.Errorf("Повреждена категория DAT")
			}
			key, kind := int(innerTag>>3), int(innerTag&7)
			if key == 1 && kind == 2 {
				codeLen, err := binary.ReadUvarint(entry)
				if err != nil || codeLen > 4096 || codeLen > uint64(entry.remaining) {
					return fmt.Errorf("Повреждены данные DAT")
				}
				buf, err := entry.readExact(int64(codeLen))
				if err != nil {
					return fmt.Errorf("Повреждены данные DAT")
				}
				code = string(buf)
				continue
			}
			switch kind {
			case 0:
				if _, err := binary.ReadUvarint(entry); err != nil {
					return fmt.Errorf("Повреждены данные DAT")
				}
			case 1:
				if err := entry.discard(8); err != nil {
					return fmt.Errorf("Повреждены данные DAT")
				}
			case 2:
				n, err := binary.ReadUvarint(entry)
				if err != nil || n > uint64(entry.remaining) || entry.discard(int64(n)) != nil {
					return fmt.Errorf("Повреждены данные DAT")
				}
			case 5:
				if err := entry.discard(4); err != nil {
					return fmt.Errorf("Повреждены данные DAT")
				}
			default:
				return fmt.Errorf("Повреждены данные DAT")
			}
		}
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("В категории DAT нет кода")
		}
		count++
	}
	if count == 0 {
		return fmt.Errorf("DAT не содержит категорий")
	}
	return nil
}

func copyGeoFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func (s *serverState) runGeoTransaction(keep, restart bool, prepare func(*serverState) map[string]any) map[string]any {
	return s.runGeoTransactionWithRename(keep, restart, prepare, renameDurable)
}

func (s *serverState) runGeoTransactionWithRename(keep, restart bool, prepare func(*serverState) map[string]any, promote func(string, string) error) map[string]any {
	geoTransactionMu.Lock()
	defer geoTransactionMu.Unlock()
	fail := func(err error) map[string]any { return map[string]any{"ok": false, "stderr": err.Error()} }
	if err := os.MkdirAll(s.cfg.GeoDir, 0755); err != nil {
		return fail(err)
	}
	stageDir, err := os.MkdirTemp(s.cfg.GeoDir, ".ruopenray-geo-stage-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(stageDir)
	entries, err := os.ReadDir(s.cfg.GeoDir)
	if err != nil {
		return fail(err)
	}
	// Stage only replacements. Existing DATs are exposed to Xray after
	// prepare, so writers never follow a link into the live asset directory.
	stage := &serverState{cfg: s.cfg, geoStaging: true, geoLiveDir: s.cfg.GeoDir, geoPendingValidators: map[string]geoHTTPValidator{}}
	stage.cfg.GeoDir = stageDir
	stage.cfg.BackupDir = filepath.Join(stageDir, "backups")
	result := prepare(stage)
	if result["ok"] != true {
		return result
	}
	changed := []string{}
	stagedEntries, err := os.ReadDir(stageDir)
	if err != nil {
		return fail(err)
	}
	for _, entry := range stagedEntries {
		if entry.Type()&os.ModeSymlink != 0 {
			return fail(fmt.Errorf("недопустимая ссылка в обновлении DAT"))
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".dat") {
			continue
		}
		stagedPath := filepath.Join(stageDir, entry.Name())
		livePath := filepath.Join(s.cfg.GeoDir, entry.Name())
		stagedSHA, err := regularFileSHA(stagedPath)
		if err != nil {
			return fail(err)
		}
		if liveSHA, err := regularFileSHA(livePath); err == nil && liveSHA == stagedSHA {
			continue
		}
		if err := validateGeoDataFile(stagedPath); err != nil {
			return fail(fmt.Errorf("%s: %w", entry.Name(), err))
		}
		changed = append(changed, entry.Name())
	}
	if len(changed) == 0 {
		s.commitGeoPendingValidators(stage.geoPendingValidators)
		result["unchanged"] = true
		result["audit"] = s.geoAudit()
		result["status"] = s.geoStatus()
		return result
	}
	var reserve uint64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".dat") {
			continue
		}
		path := filepath.Join(s.cfg.GeoDir, entry.Name())
		if containsString(changed, entry.Name()) {
			if entry.Type()&os.ModeSymlink == 0 {
				info, e := entry.Info()
				if e != nil {
					return fail(e)
				}
				reserve += uint64(info.Size())
			}
			continue
		}
		staged := filepath.Join(stageDir, entry.Name())
		if _, e := os.Lstat(staged); !os.IsNotExist(e) {
			continue
		}
		live, e := filepath.Abs(path)
		if e != nil {
			return fail(e)
		}
		if e = os.Symlink(live, staged); e != nil {
			if e = copyGeoFile(path, staged); e != nil {
				return fail(e)
			}
		}
	}
	if e := s.checkGeoStorageHeadroom(minGeoUpdateFreeBytes + reserve); e != nil {
		return fail(e)
	}
	cfg, err := s.readActiveConfig()
	if err != nil {
		return fail(err)
	}
	if test := stage.validateConfig(cfg); test["ok"] != true {
		return map[string]any{"ok": false, "stderr": "Xray не принимает конфигурацию с новыми geo-базами; рабочие файлы сохранены", "test": test}
	}
	// The full Xray test covered all referenced DATs, including unchanged links.
	auditRes := stage.checkGeoAuditInternal(cfg, "active", true)
	result["audit"] = auditRes["audit"]
	journalReady := false
	var backup string
	if keep {
		if err := os.MkdirAll(s.cfg.BackupDir, 0700); err != nil {
			return fail(err)
		}
		if err := checkStorage(s.cfg.BackupDir, reserve+minGeoUpdateFreeBytes); err != nil {
			return fail(err)
		}
		backup, err = os.MkdirTemp(s.cfg.BackupDir, "geo-transaction-")
		if err != nil {
			return fail(err)
		}

		defer func() {
			if backup != "" && !journalReady {
				_ = os.RemoveAll(backup)
			}
		}()
		for _, name := range changed {
			path := filepath.Join(s.cfg.GeoDir, name)
			if info, err := os.Lstat(path); err == nil {
				if info.Mode()&os.ModeSymlink != 0 {
					target, e := os.Readlink(path)
					if e != nil {
						return fail(e)
					}
					if e = writeFileAtomic(filepath.Join(backup, name+".symlink"), []byte(target), 0600); e != nil {
						return fail(e)
					}
					continue
				}
				if err := copyGeoFile(path, filepath.Join(backup, name)); err != nil {
					return fail(err)
				}
			} else if !os.IsNotExist(err) {
				return fail(err)
			}
		}
	}
	// Re-check after optional user backups on a shared filesystem.
	if keep {
		if err := s.checkGeoStorageHeadroom(minGeoUpdateFreeBytes + reserve); err != nil {
			return fail(err)
		}
	}
	journalDir, err := os.MkdirTemp(s.cfg.DataDir, ".geo-transaction-")
	if err != nil {
		return fail(err)
	}
	var snapshots []recoveryFile

	cleanupRecovery := func() {
		retired, err := retireRecoveryDirectory(journalDir)
		if err != nil {
			return
		}
		for _, f := range snapshots {
			if f.Backup != "" {
				os.Remove(f.Backup)
			}
		}
		os.RemoveAll(retired)
		syncDirectory(s.cfg.DataDir)
	}
	defer func() {
		if !journalReady {
			cleanupRecovery()
		}
	}()
	for _, name := range changed {
		f, e := prepareRecoveryFile(filepath.Join(s.cfg.GeoDir, name), ".ruopenray-geo-rollback-")
		if e != nil {
			return fail(e)
		}
		snapshots = append(snapshots, f)
	}
	if err = saveTransactionRecovery(journalDir, transactionRecovery{Version: 1, Kind: "geo", Files: snapshots, GeoDir: s.cfg.GeoDir, Restart: restart}); err != nil {
		return fail(err)
	}
	journalReady = true

	rollback := func() error {
		var errors []string
		for _, f := range snapshots {
			if err := restoreRecoveryFile(f); err != nil {
				errors = append(errors, filepath.Base(f.Path)+": "+err.Error())
			}
		}
		if len(errors) > 0 {
			return fmt.Errorf("%s", strings.Join(errors, "; "))
		}
		if err := commitTransactionRecovery(journalDir); err != nil {
			return err
		}
		cleanupRecovery()
		return nil
	}
	for _, name := range changed {
		if err := promote(filepath.Join(stageDir, name), filepath.Join(s.cfg.GeoDir, name)); err != nil {
			return map[string]any{"ok": false, "stderr": err.Error(), "rollbackError": fmt.Sprint(rollback()), "rollbackBackup": backup}
		}
	}
	activation := map[string]any{"ok": true, "skipped": true, "stdout": "Xray не перезапускался"}
	if restart {
		activation = s.serviceAction("restart")
	}
	if activation["ok"] != true {
		restoreErr := rollback()
		var restored map[string]any
		if restoreErr == nil {
			restored = s.serviceAction("restart")
		}
		return map[string]any{"ok": false, "stderr": "Новые geo-базы не активированы; выполнен откат", "restart": activation, "rollback": restored, "rollbackError": fmt.Sprint(restoreErr), "rollbackBackup": backup}
	}
	if err := commitTransactionRecovery(journalDir); err != nil {
		restoreErr := rollback()
		var restored map[string]any
		if restart && restoreErr == nil {
			restored = s.serviceAction("restart")
		}
		return map[string]any{"ok": false, "stderr": err.Error(), "rollback": restored, "rollbackError": fmt.Sprint(restoreErr), "rollbackBackup": backup}
	}
	if keep {
		if err := completeGeoBackup(backup); err != nil {
			result["backupWarning"] = "Резервная копия сохранена, но не отмечена для автоматической очистки: " + err.Error()
			result["stdout"] = fmt.Sprint(result["stdout"]) + "\n" + fmt.Sprint(result["backupWarning"])
		}
	}
	cleanupRecovery()
	s.commitGeoPendingValidators(stage.geoPendingValidators)
	if keep {
		result["rollbackBackup"] = backup
	}
	result["restart"], result["status"], result["changedFiles"] = activation, s.geoStatus(), changed
	return result
}
