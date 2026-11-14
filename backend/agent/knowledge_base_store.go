package agent

// 028 批次：知识库（KB）存储层按用户隔离。
//
// 背景
// ----
// Web 端多用户共用一份 stock.db，但知识库是**文件型**数据（chromem 向量库 + JSON 元信息 +
// 图谱 JSON 文件），原先全部落在全局 deepAgentRootDir() 下 → 多用户间互相可见。
//
// 决策（用户已确认）
// --------------
//   · **用户自建 KB = 私有**：按 userID 物理分离，仅本人可见、可写。
//   · **系统内置共享 KB = 共享**：当前仅 "A股基础数据"（公共市场资料），
//     物理只存一份（userID=0 全局目录），所有用户列表可见但**只读**。
//   · 桌面端 userID=0 → 走原全局目录，**行为与路径零变化**。
//
// 实现方式
// --------
// 沿用 014 批次「用户画像」的文件型隔离先例（backend/agent/user_profile_learner.go:79）：
//   UserRootDir(0)          = RootDir()                      （桌面端主路径）
//   UserRootDir(userID>0)   = RootDir()/users/<userID>/      （Web 端按用户独立目录）
//
// 共享型判定不靠硬编码 userID，而靠「KB 名是否在系统内置白名单」：
// 系统内置 KB 是公共市场数据，强制私有化会导致每个用户重复向量化同一批数据
// （embedding 成本 ×N）且语义错误。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/philippgille/chromem-go"

	"go-stock/backend/logger"
)

// kbMetaStore KB 元信息存储（按用户分片）
//
// 原实现是「进程内单例 + 单一 JSON 文件」，无法承载多用户。改为按 userID 分片：
// 每个用户一份 {once, mu, path, inMemory}。
type kbMetaStore struct {
	once sync.Once
	mu   sync.RWMutex
	// path 该分片的元信息 JSON 文件路径
	path string
	// inMemory 该分片的 KB 元信息缓存
	inMemory map[string]*KnowledgeBaseInfo
}

// kbMetaStores KB 元信息存储分片注册表（key = userID）
//
// userID=0 是桌面端/共享型分片，路径与改造前完全一致。
var (
	kbMetaStoresMu sync.Mutex
	kbMetaStores   = make(map[uint]*kbMetaStore)
)

// 系统内置共享 KB 白名单
//
// 这些 KB 由系统后台自动维护（写入公共市场数据），对所有用户可见但只读。
// 新增系统内置 KB 时必须同步登记，否则会被误判为用户私有 KB。
var systemSharedKBNames = map[string]bool{
	StockBasicInfoKBName: true,
}

// IsSystemSharedKBName 判断指定 KB 名是否为系统内置共享 KB
//
// 判定依据是**系统常量白名单**，而非 userID 硬编码：
// 共享型数据物理只存一份（userID=0），用户只读引用。
func IsSystemSharedKBName(kbName string) bool {
	return systemSharedKBNames[kbName]
}

// kbStoreForUserID 获取（并按需初始化）指定用户的 KB 元信息存储分片
//
// userID=0 → 桌面端/共享型分片，路径 = <RootDir>/memory/vector_store/.kb_meta.json（与改造前一致）
// userID>0 → 私有分片，路径 = <RootDir>/users/<uid>/memory/vector_store/.kb_meta.json
func kbStoreForUserID(userID uint) *kbMetaStore {
	kbMetaStoresMu.Lock()
	defer kbMetaStoresMu.Unlock()
	if st, ok := kbMetaStores[userID]; ok {
		return st
	}
	st := &kbMetaStore{}
	st.init(userID)
	kbMetaStores[userID] = st
	return st
}

// init 懒加载本分片的元信息（读取 JSON 文件到内存），幂等
func (s *kbMetaStore) init(userID uint) {
	s.once.Do(func() {
		s.path = kbMetaPathForUserID(userID)
		s.inMemory = make(map[string]*KnowledgeBaseInfo)

		if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
			logger.SugaredLogger.Warnf("initKBMeta(user=%d): 创建元信息目录失败: %v (path=%s)", userID, err, filepath.Dir(s.path))
			return
		}

		raw, err := os.ReadFile(s.path)
		if err != nil {
			if !os.IsNotExist(err) {
				logger.SugaredLogger.Warnf("initKBMeta(user=%d): 读取元信息文件失败: %v (path=%s)", userID, err, s.path)
			}
			return
		}
		if err := json.Unmarshal(raw, &s.inMemory); err != nil {
			logger.SugaredLogger.Warnf("initKBMeta(user=%d): 解析元信息 JSON 失败: %v (path=%s)", userID, err, s.path)
			s.inMemory = make(map[string]*KnowledgeBaseInfo)
		}
	})
}

// persist 将本分片的元信息原子写入磁盘（调用方需自行持有写锁）
func (s *kbMetaStore) persist() error {
	if s.path == "" {
		return fmt.Errorf("KB 元信息路径未初始化")
	}
	data, err := json.MarshalIndent(s.inMemory, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 KB 元信息失败: %w", err)
	}
	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("写入 KB 元信息临时文件失败: %w", err)
	}
	return os.Rename(tmpPath, s.path)
}

// kbMetaPathForUserID 计算指定用户分片的元信息文件路径
//
// userID=0 → 全局主路径（桌面端 / 共享型），与 028 改造前完全一致
// userID>0 → UserRootDir(userID) 下的独立目录
func kbMetaPathForUserID(userID uint) string {
	root := UserRootDir(userID)
	return filepath.Join(root, memoryDirName, vectorStoreDirName, kbMetaFileName)
}

// kbVectorStoreDirForUserID 计算指定用户分片的向量库目录
func kbVectorStoreDirForUserID(userID uint) string {
	root := UserRootDir(userID)
	return filepath.Join(root, memoryDirName, vectorStoreDirName)
}

// kbOwnerUserID 判定某个 KB 的归属用户
//
// 规则：
//   · 系统内置共享 KB → 归属 userID=0（物理只存一份，所有用户只读引用）
//   · 其余 KB → 归属其所在分片的 userID
//
// ⚠️ 注意：调用方必须传入「该 KB 名在此分片中确实存在」的前提；
// 本函数只做归属定性，不做存在性校验。
func kbOwnerUserID(userID uint, kbName string) uint {
	if IsSystemSharedKBName(kbName) {
		return 0
	}
	return userID
}

// kbExistsForUser 判断 KB 是否对指定用户可见
//
// 可见 = 存在且（属于该用户私有分片 或 是系统内置共享 KB）
func kbExistsForUser(userID uint, kbName string) bool {
	// 私有分片内查找
	if st := kbStoreForUserID(userID); st != nil {
		st.mu.RLock()
		_, ok := st.inMemory[kbName]
		st.mu.RUnlock()
		if ok {
			return true
		}
	}
	// 系统内置共享 KB → 在共享分片查找
	if IsSystemSharedKBName(kbName) {
		if st := kbStoreForUserID(0); st != nil {
			st.mu.RLock()
			_, ok := st.inMemory[kbName]
			st.mu.RUnlock()
			return ok
		}
	}
	return false
}

// kbIsSharedForUser 判断 KB 对指定用户是否为共享（只读）型
func kbIsSharedForUser(userID uint, kbName string) bool {
	if !IsSystemSharedKBName(kbName) {
		return false
	}
	// 共享 KB 只存在于 userID=0 分片；用户私有分片里即使同名也不是共享型
	if st := kbStoreForUserID(userID); st != nil {
		st.mu.RLock()
		_, ok := st.inMemory[kbName]
		st.mu.RUnlock()
		if ok {
			return false
		}
	}
	return true
}

// kbShardRef 解析后的 KB 分片引用
type kbShardRef struct {
	// Store 该 KB 所在分片的元信息存储
	Store *kbMetaStore
	// OwnerUserID 该 KB 的归属 userID（共享型 = 0）
	OwnerUserID uint
	// Info 该 KB 的元信息
	Info *KnowledgeBaseInfo
}

// resolveKBShardFor 解析 KB 落在哪个分片（**私有优先 → 共享回落**）
//
// ⚠️ 这是 KB 可见性口径的**唯一来源**（022~025 纪律：读、写、运行时三处必须同口径）：
//   ① 先查 userID 自己的分片（私有 KB）
//   ② 未命中且属系统内置共享 KB → 回落 userID=0 分片（共享 KB）
//
// 读路径用 OwnerUserID 去取向量库与 collection；
// 写路径必须额外校验 OwnerUserID == userID，否则会写成他人/系统的副本。
func resolveKBShardFor(userID uint, kbName string) (*kbShardRef, bool) {
	kbName = strings.TrimSpace(kbName)
	if kbName == "" {
		return nil, false
	}
	if st := kbStoreForUserID(userID); st != nil {
		st.init(userID)
		st.mu.RLock()
		info, ok := st.inMemory[kbName]
		st.mu.RUnlock()
		if ok && info != nil {
			return &kbShardRef{Store: st, OwnerUserID: userID, Info: info}, true
		}
	}
	// 共享回落（仅系统内置共享 KB）
	if IsSystemSharedKBName(kbName) {
		if st := kbStoreForUserID(0); st != nil {
			st.init(0)
			st.mu.RLock()
			info, ok := st.inMemory[kbName]
			st.mu.RUnlock()
			if ok && info != nil {
				return &kbShardRef{Store: st, OwnerUserID: 0, Info: info}, true
			}
		}
	}
	return nil, false
}

// kbStatusKey 生成「向量化状态」的内部 map key
//
// ⚠️ 不能直接用 KB 名做 key：私有 KB 在不同用户下可能同名，
// 用裸 KB 名会让 A 用户的向量化进度出现在 B 用户的轮询结果里（028 隔离缺口）。
// 内部 key 必须带 userID 前缀；对外暴露时再剥掉前缀（见 GetAllKBVectorizingStatusesByUserID）。
func kbStatusKey(userID uint, kbName string) string {
	return fmt.Sprintf("u%d:%s", userID, kbName)
}

// ---------------------------------------------------------------------------
// 向量库分片
// ---------------------------------------------------------------------------

// kbVectorStore 每个用户的 chromem 向量库实例
type kbVectorStore struct {
	mu     sync.Mutex
	db     *chromem.DB
	coll   *chromem.Collection
	err    error
	inited bool
}

// kbVectorStores 向量库实例注册表（key = userID）
var (
	kbVectorStoresMu sync.Mutex
	kbVectorStores   = make(map[uint]*kbVectorStore)
)

// vectorStoreForUserID 获取（并按需初始化）指定用户的向量库实例
//
// userID=0 → <RootDir>/memory/vector_store（桌面端 / 共享型，与改造前一致）
// userID>0 → <RootDir>/users/<uid>/memory/vector_store（私有隔离）
func vectorStoreForUserID(userID uint) *kbVectorStore {
	kbVectorStoresMu.Lock()
	defer kbVectorStoresMu.Unlock()
	if vs, ok := kbVectorStores[userID]; ok {
		return vs
	}
	vs := &kbVectorStore{}
	kbVectorStores[userID] = vs
	return vs
}

// ensureInit 初始化本分片的向量库（幂等）
func (v *kbVectorStore) ensureInit(userID uint) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.inited && v.db != nil && v.coll != nil {
		return
	}

	defer func() {
		if r := recover(); r != nil {
			v.err = fmt.Errorf("panic: %v", r)
			logger.SugaredLogger.Errorf("initVectorStore(user=%d) panic: %v", userID, r)
		}
	}()

	storePath := kbVectorStoreDirForUserID(userID)
	if storePath == "" || storePath == "." {
		v.err = fmt.Errorf("向量库路径无效 (user=%d)", userID)
		return
	}

	// 创建持久化 DB（目录不存在时 chromem-go 会自动创建）
	db, err := chromem.NewPersistentDB(storePath, false /* compress */)
	if err != nil {
		v.err = fmt.Errorf("创建持久化向量库失败: %w", err)
		logger.SugaredLogger.Errorf("向量库初始化失败(user=%d): %v (path=%s)", userID, err, storePath)
		return
	}

	// 选取可用的 AIConfig 用于构造 embedding 函数
	embedFunc, aiCfgInfo, err := buildEmbeddingFunc()
	if err != nil {
		v.err = fmt.Errorf("构造 embedding 函数失败: %w", err)
		logger.SugaredLogger.Warnf("向量库 embedding 未就绪(user=%d): %v (将降级到文件名扫描)", userID, err)
		return
	}

	coll, err := db.GetOrCreateCollection(longTermMemoryCollectionName, nil, embedFunc)
	if err != nil {
		v.err = fmt.Errorf("创建 collection 失败: %w", err)
		logger.SugaredLogger.Errorf("向量库 collection 创建失败(user=%d): %v", userID, err)
		return
	}

	v.db = db
	v.coll = coll
	v.err = nil
	v.inited = true
	logger.SugaredLogger.Infof("向量库已就绪: user=%d path=%s collection=%s docs=%d embedding=%s",
		userID, storePath, longTermMemoryCollectionName, coll.Count(), aiCfgInfo)
}

// db 返回本分片的 chromem.DB（未就绪返回 nil）
func (v *kbVectorStore) dbHandle(userID uint) *chromem.DB {
	v.ensureInit(userID)
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.db
}

// collHandle 返回本分片的 qa_history collection（未就绪返回 nil）
func (v *kbVectorStore) collHandle(userID uint) *chromem.Collection {
	v.ensureInit(userID)
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.coll
}

// errHandle 返回本分片的初始化错误
func (v *kbVectorStore) errHandle() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}

// resetVectorStores 重置所有向量库实例（切换向量服务后调用）
func resetVectorStores() {
	kbVectorStoresMu.Lock()
	defer kbVectorStoresMu.Unlock()
	for _, vs := range kbVectorStores {
		vs.mu.Lock()
		vs.db = nil
		vs.coll = nil
		vs.err = nil
		vs.inited = false
		vs.mu.Unlock()
	}
}

