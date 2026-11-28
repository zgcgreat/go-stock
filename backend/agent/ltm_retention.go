package agent

// ltm_retention.go — 长期记忆保留策略（041 上游同步 + 本地隔离改造）。
//
// 上游 8892bde/8752f7c 的 pruneLongTermMemory 按全局 date 删除，忽略了
// dev-web 028 批次写入的 Metadata["user"]：用户 A 的大量写入会导致用户 B 的旧记忆被删。
// 本文件按 user 分组独立应用保留策略，杜绝跨用户数据破坏。
//
// 适配本地单库结构（compress=false）：<rootDir>/memory/.vectorstore/<hash>/<id>.gob。

import (
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/philippgille/chromem-go"

	"go-stock/backend/data"
	"go-stock/backend/logger"
)

const (
	ltmPruneMarkFile = ".last_prune"
	ltmPruneInterval = 24 * time.Hour
)

// ltmDocInfo 保留策略扫描所需的文档摘要（含所属用户）。
type ltmDocInfo struct {
	id   string
	date string // metadata "date"（YYYY-MM-DD）
	user string // metadata "user"（用户维度，空串=机器默认用户）
}

// ltmHash2hex 与 chromem-go 持久目录命名一致（sha256 前 4 字节 hex）。
func ltmHash2hex(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:4])
}

// ltmStoreDir 本地单库向量目录 <rootDir>/memory/.vectorstore/<hash>/。
func ltmStoreDir() string {
	root := deepAgentRootDir()
	if root == "" || root == "." {
		return ""
	}
	return filepath.Join(root, memoryDirName, vectorStoreDirName, ltmHash2hex(longTermMemoryCollectionName))
}

// readLTMDocInfo 解码单个 .gob 文档，提取 (ID, date, user)。
func readLTMDocInfo(path string) (ltmDocInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return ltmDocInfo{}, err
	}
	defer func() { _ = f.Close() }()
	var doc chromem.Document
	if err := gob.NewDecoder(f).Decode(&doc); err != nil {
		return ltmDocInfo{}, err
	}
	return ltmDocInfo{
		id:   doc.ID,
		date: doc.Metadata["date"],
		user: doc.Metadata["user"],
	}, nil
}

// scanLTMDocInfos 并行扫描向量目录，解码所有文档的 (ID, date, user)。
func scanLTMDocInfos() ([]ltmDocInfo, error) {
	dir := ltmStoreDir()
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "00000000") || name == ltmPruneMarkFile {
			continue // collection 元数据文件 + 防抖标记
		}
		if strings.HasSuffix(name, ".gob") {
			files = append(files, filepath.Join(dir, name))
		}
	}
	if len(files) == 0 {
		return nil, nil
	}

	results := make([]ltmDocInfo, len(files))
	var (
		mu    sync.Mutex
		nextI int
		wg    sync.WaitGroup
	)
	worker := func() {
		defer wg.Done()
		for {
			mu.Lock()
			i := nextI
			nextI++
			mu.Unlock()
			if i >= len(files) {
				return
			}
			info, err := readLTMDocInfo(files[i])
			if err != nil {
				logger.SugaredLogger.Debugf("保留策略: 解码文档失败，跳过 %s: %v", filepath.Base(files[i]), err)
				continue
			}
			results[i] = info
		}
	}
	for i := 0; i < 8 && i < len(files); i++ {
		wg.Add(1)
		go worker()
	}
	wg.Wait()

	out := results[:0]
	for _, info := range results {
		if info.id != "" {
			out = append(out, info)
		}
	}
	return out, nil
}

// ltmPrunedRecently 判断距上次清理是否不足 24h。
func ltmPrunedRecently() bool {
	dir := ltmStoreDir()
	if dir == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, ltmPruneMarkFile))
	if err != nil {
		return false
	}
	return time.Since(fi.ModTime()) < ltmPruneInterval
}

// markLTMPruned 写入清理标记。
func markLTMPruned() error {
	dir := ltmStoreDir()
	if dir == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, ltmPruneMarkFile), []byte(time.Now().Format(time.RFC3339)), 0644)
}

// pruneLongTermMemoryAsync 异步触发（后台 goroutine，不阻塞调用方）。
func pruneLongTermMemoryAsync(force bool) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.SugaredLogger.Errorf("pruneLongTermMemory panic: %v", r)
			}
		}()
		if err := pruneLongTermMemory(force); err != nil {
			logger.SugaredLogger.Warnf("长期记忆保留策略清理失败: %v", err)
		}
	}()
}

// TriggerLongTermMemoryPrune 供设置页保存保留策略后强制触发一次。
func TriggerLongTermMemoryPrune() {
	pruneLongTermMemoryAsync(true)
}

// pruneLongTermMemory 按 user 分组应用保留策略：每组独立按 date 升序删除超期/超限记录。
// 这是与上游的关键差异——杜绝 A 用户的写入触发 B 用户的记忆被删。
func pruneLongTermMemory(force bool) error {
	if longTermMemoryColl == nil {
		return nil
	}
	maxCount := data.GetLongTermMemoryMaxCount()
	retentionDays := data.GetLongTermMemoryRetentionDays()
	if maxCount <= 0 && retentionDays <= 0 {
		return nil
	}
	total := longTermMemoryColl.Count()
	if total == 0 {
		return nil
	}
	if !force && total <= maxCount && ltmPrunedRecently() {
		return nil
	}

	docs, err := scanLTMDocInfos()
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return nil
	}

	// 按 user 分组
	byUser := make(map[string][]ltmDocInfo)
	for _, d := range docs {
		byUser[d.user] = append(byUser[d.user], d)
	}

	var delIDs []string
	for _, group := range byUser {
		// 每组内按 date 升序（无 date 的排最后，视为最新保留）
		sort.Slice(group, func(i, j int) bool {
			if group[i].date == group[j].date {
				return group[i].id < group[j].id
			}
			if group[i].date == "" {
				return false
			}
			if group[j].date == "" {
				return true
			}
			return group[i].date < group[j].date
		})

		groupDel := make(map[string]bool)
		if retentionDays > 0 {
			cutoff := time.Now().AddDate(0, 0, -retentionDays).Format("2006-01-02")
			for _, d := range group {
				if d.date != "" && d.date < cutoff {
					groupDel[d.id] = true
				}
			}
		}
		remaining := len(group) - len(groupDel)
		if maxCount > 0 && remaining > maxCount {
			for _, d := range group {
				if groupDel[d.id] {
					continue
				}
				if remaining <= maxCount {
					break
				}
				groupDel[d.id] = true
				remaining--
			}
		}
		for id := range groupDel {
			delIDs = append(delIDs, id)
		}
	}

	if len(delIDs) == 0 {
		_ = markLTMPruned()
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := longTermMemoryColl.Delete(ctx, nil, nil, delIDs...); err != nil {
		return fmt.Errorf("删除过期记录失败: %w", err)
	}
	logger.SugaredLogger.Infof("长期记忆保留策略清理完成: 删除 %d 条，保留 %d 条（上限=%d/用户，保留天数=%d）",
		len(delIDs), total-len(delIDs), maxCount, retentionDays)
	_ = markLTMPruned()
	return nil
}
