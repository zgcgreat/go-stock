#!/usr/bin/env bash
# static_checks.sh —— 014 批次 T23「静态检查」。
#
# 产出 STATIC-01 ~ STATIC-05 五项结论：
#   STATIC-01  ApplyUserFilter 引用点数量（断言 ≥5）与手写 Where("user_id = ?") 残留清单
#   STATIC-02  crypto fallback key 长度断言（16/24/32 之一）
#   STATIC-03  server.go 中每条 protected 路由是否挂了 AuthRequired（逐条匹配，列出未挂的）
#   STATIC-04  本批次新增代码中不出现新的 SQLite 专有语法（pragma_ / sqlite_ / AUTOINCREMENT）
#   STATIC-05  internal/handlers → server.go 路由 → 前端调用 三处成对集合差
#
# 设计口径说明（重要）：
#   STATIC-05 的「第三层」用**前端实际请求路径**而不是 bridge 的导出函数名。
#   原因：Web 端有两种调用形态——(a) bridge 里按函数名导出并直连 REST；
#   (b) 通过 apiService.client / api.js 直连 REST。函数名可能与 handler 名不同
#   （例如 handler `GetStockBasics` ↔ 前端 `getStockBasics`），但**路径必须落地**。
#   012 批次血泪正是「文件同步到位 ≠ 能力可达」，所以这里比路径，不比名字。
#
# 退出码：0 = 全部通过；1 = 有 FAIL 项。

set -uo pipefail

# 仓库根目录（脚本位于 <repo>/tools/isolation-verify/）
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT" || exit 1

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

FAILED=0

pass() { echo "[PASS] $*"; }
fail() { echo "[FAIL] $*"; FAILED=1; }
info() { echo "       $*"; }

echo "==========================================================================="
echo " 014 批次静态检查（STATIC-01 ~ STATIC-05）"
echo " 仓库: $REPO_ROOT"
echo "==========================================================================="

# ---------------------------------------------------------------------------
# STATIC-01  ApplyUserFilter 引用点数量 + 手写 user_id 过滤残留清单
# ---------------------------------------------------------------------------
echo ""
echo "---------------------------------------------------------------------------"
echo " STATIC-01  统一过滤助手 ApplyUserFilter 的使用情况"
echo "---------------------------------------------------------------------------"

# 只统计非测试文件的调用点（定义点本身不算调用）
APPLY_REFS=$(grep -rn "ApplyUserFilter(" --include="*.go" backend/ internal/ 2>/dev/null \
  | grep -v "_test\.go" \
  | grep -v "func ApplyUserFilter" \
  | wc -l | tr -d ' ')

if [ "$APPLY_REFS" -ge 5 ]; then
  pass "STATIC-01 ApplyUserFilter 调用点 $APPLY_REFS 个（阈值 ≥5）"
else
  fail "STATIC-01 ApplyUserFilter 调用点仅 $APPLY_REFS 个（阈值 ≥5），统一过滤助手形同虚设"
fi

# 手写过滤残留清单（只报告，不作为 FAIL —— 存量代码量大，属已知欠账）
MANUAL_WHERE=$(grep -rn 'Where("user_id' --include="*.go" backend/ internal/ 2>/dev/null | grep -v "_test\.go")
MANUAL_COUNT=$(printf '%s' "$MANUAL_WHERE" | grep -c . )
info "手写 Where(\"user_id = ?\") 残留 $MANUAL_COUNT 处（清单如下，属已知欠账，非本批次 FAIL）："
printf '%s\n' "$MANUAL_WHERE" | sed 's/^/         /' | head -40
if [ "$MANUAL_COUNT" -gt 40 ]; then
  info "         ...（其余 $((MANUAL_COUNT - 40)) 处略）"
fi

# 反向检查：是否存在**同一函数内既有统一助手又有手写**的重复实现
echo ""
info "统一助手覆盖文件："
grep -rln "ApplyUserFilter(" --include="*.go" backend/ internal/ 2>/dev/null \
  | grep -v "_test\.go" | sed 's/^/         /'

# ---------------------------------------------------------------------------
# STATIC-02  crypto fallback key 长度
# ---------------------------------------------------------------------------
echo ""
echo "---------------------------------------------------------------------------"
echo " STATIC-02  AES fallback 密钥长度合法性"
echo "---------------------------------------------------------------------------"

CRYPTO_FILE="backend/security/crypto.go"
if [ ! -f "$CRYPTO_FILE" ]; then
  fail "STATIC-02 未找到 $CRYPTO_FILE"
else
  # 提取 devFallbackKey 常量的字面量
  FALLBACK=$(grep -oE 'devFallbackKey\s*=\s*"[^"]*"' "$CRYPTO_FILE" | head -1 \
    | sed -E 's/.*"([^"]*)"/\1/')
  if [ -z "$FALLBACK" ]; then
    fail "STATIC-02 未能在 $CRYPTO_FILE 中定位 devFallbackKey 常量"
  else
    FALLBACK_LEN=${#FALLBACK}
    echo "       devFallbackKey = \"$FALLBACK\"（$FALLBACK_LEN 字节）"
    if [ "$FALLBACK_LEN" -eq 16 ] || [ "$FALLBACK_LEN" -eq 24 ] || [ "$FALLBACK_LEN" -eq 32 ]; then
      pass "STATIC-02 fallback 密钥长度 $FALLBACK_LEN 字节，属 AES 合法长度（16/24/32）"
    else
      fail "STATIC-02 fallback 密钥长度 $FALLBACK_LEN 字节，不是 AES 合法长度（16/24/32）→ aes.NewCipher 会失败"
    fi
  fi

  # normalizeKey 必须存在（保证两个分支都归一化到 32 字节）
  if grep -q "func normalizeKey" "$CRYPTO_FILE"; then
    pass "STATIC-02 normalizeKey 归一化函数存在（环境变量分支与开发密钥分支共用）"
  else
    fail "STATIC-02 $CRYPTO_FILE 缺少 normalizeKey 归一化函数"
  fi

  # 兜底：不得存在长度非法的历史常量残留（只查代码，注释不算）
  if grep -nE "^[^/]*\"go-stock-dev-insecure-secret-key-change-me\"" "$CRYPTO_FILE" >/dev/null 2>&1; then
    fail "STATIC-02 $CRYPTO_FILE 仍残留 43 字节的历史 fallback 常量"
  fi
fi

# ---------------------------------------------------------------------------
# STATIC-03  protected 路由是否挂 AuthRequired
# ---------------------------------------------------------------------------
echo ""
echo "---------------------------------------------------------------------------"
echo " STATIC-03  server.go 每条 protected 路由的认证中间件覆盖"
echo "---------------------------------------------------------------------------"

SERVER_GO="internal/webserver/server.go"

# 收集所有「挂在 protected / 各 admin 子组」上的路由行号
# 认证组的判定：protected 组用 protected.Use(middleware.AuthRequired())
# admin 子组用 AdminRequired()（它是 AdminRequired 的强化版，隐含要求已登录）
#
# 解析逻辑放在独立脚本 _static_routes.py，STATIC-05 的基线差集复用同一解析器，
# 保证「当前」与「基线」两侧口径完全一致。
python3 "$SCRIPT_DIR/_static_routes.py" "$SERVER_GO" > "$TMP_DIR/routes.txt" 2>/dev/null

# Windows 版 Python 的 stdout 默认输出 CRLF，会给最后一列带上 \r，
# 导致 bash 的 [ -n "$mws" ] 恒真（把「无中间件」误判为「有中间件」）。
# 这里统一剥掉行尾 \r。
tr -d '\r' < "$TMP_DIR/routes.txt" > "$TMP_DIR/routes.clean"
mv "$TMP_DIR/routes.clean" "$TMP_DIR/routes.txt"

TOTAL_ROUTES=$(wc -l < "$TMP_DIR/routes.txt" | tr -d ' ')
info "共解析到 $TOTAL_ROUTES 条路由注册"
# 找出「不在 protected 保护范围内」的路由：
#   - public / auth 组：免认证或自带认证，属预期
#   - protected 及其子组：必须有 AuthRequired 或 AdminRequired
UNPROTECTED="$TMP_DIR/unprotected.txt"
: > "$UNPROTECTED"

while IFS=$'\t' read -r lineno var method rpath handler mws; do
  [ -z "$lineno" ] && continue
  # 相对路径（去掉 /api/v1 前缀），用于 public/auth 的白名单判定
  relpath="${rpath#/api/v1}"
  case "$var" in
    public)
      # 公开组必须**没有**任何认证中间件
      if [ -n "$mws" ]; then
        printf '%s\t%s\t%s\t%s\t%s\n' "$lineno" "$var" "$method" "$rpath" "$mws" >> "$UNPROTECTED"
      fi
      ;;
    auth)
      # 认证组：register/login 免认证，logout 必须挂 AuthRequired
      case "$relpath" in
        /auth/register|/auth/login) ;;
        *)
          if ! echo "$mws" | grep -q "AuthRequired"; then
            printf '%s\t%s\t%s\t%s\t%s\n' "$lineno" "$var" "$method" "$rpath" "$mws" >> "$UNPROTECTED"
          fi
          ;;
      esac
      ;;
    protected|globalAdmin|okxAdmin|policyAdmin|hotMoneyAdmin|reviewAdmin|conceptAdmin|skillAdmin|mcpAdmin|strategyAdmin|backtestAdmin|admin)
      # 受保护组：必须有 AuthRequired 或 AdminRequired
      if ! echo "$mws" | grep -qE "AuthRequired|AdminRequired"; then
        printf '%s\t%s\t%s\t%s\t%s\n' "$lineno" "$var" "$method" "$rpath" "$mws" >> "$UNPROTECTED"
      fi
      ;;
  esac
done < "$TMP_DIR/routes.txt"

UNPROTECTED_COUNT=$(wc -l < "$UNPROTECTED" | tr -d ' ')
if [ "$UNPROTECTED_COUNT" -eq 0 ]; then
  pass "STATIC-03 全部受保护路由均已挂 AuthRequired / AdminRequired"
else
  fail "STATIC-03 有 $UNPROTECTED_COUNT 条路由缺少认证中间件："
  sed 's/^/         行号 /; s/\t/  /g' "$UNPROTECTED" | head -30
fi

# 公开路由清单（应只有 /public/health）
echo ""
info "免认证路由清单（预期仅 public/health 与 auth/register|login）："
awk -F'\t' '$2=="public" || ($2=="auth" && ($4=="/register" || $4=="/login")) {printf "         %s %s\n", $3, $4}' "$TMP_DIR/routes.txt"

# ---------------------------------------------------------------------------
# STATIC-04  新代码不使用 SQLite 专有语法
# ---------------------------------------------------------------------------
echo ""
echo "---------------------------------------------------------------------------"
echo " STATIC-04  SQLite 专有语法检查（pragma_ / sqlite_ / AUTOINCREMENT）"
echo "---------------------------------------------------------------------------"

# 本批次新增/修改的代码文件范围：014 批次涉及的核心文件
# 用 git diff 找出相对基线 commit 有改动的 Go 文件（排除测试文件与工具目录）
BASE_COMMIT="${BASE_COMMIT:-a383bd2}"
CHANGED_GO=$(git diff --name-only "$BASE_COMMIT" HEAD -- '*.go' 2>/dev/null \
  | grep -v "_test\.go" \
  | grep -v "^tools/" \
  | grep -v "^third_party/" \
  | grep -v "^frontend/")
# 加上工作区未提交的改动
WORKTREE_GO=$(git diff --name-only HEAD -- '*.go' 2>/dev/null \
  | grep -v "_test\.go" | grep -v "^tools/" | grep -v "^third_party/")
CHANGED_GO=$(printf '%s\n%s\n' "$CHANGED_GO" "$WORKTREE_GO" | sed '/^$/d' | sort -u)

if [ -z "$CHANGED_GO" ]; then
  info "未检出本批次改动的 Go 文件（git diff 结果为空），跳过文件级检查"
else
  info "本批次改动涉及的 Go 文件（$(( $(printf '%s\n' "$CHANGED_GO" | wc -l) )) 个）："
  printf '%s\n' "$CHANGED_GO" | sed 's/^/         /'
  echo ""

  # 判定口径（依据 02-design.md §设计风险表「SQLite 专有语法已在迁移中」）：
  #   项目**已经**是 SQLite-only（GORM + modernc.org/sqlite），既有代码
  #   （web_migrations.go:62 等）早就在用 pragma_table_info / sqlite_master。
  #   因此本检查不是"禁止出现 SQLite 语法"，而是"**不得引入基线中没有的新语法**"——
  #   即与修复前基线做集合差：基线已存在的语法（沿用既有模式）不判失败，
  #   基线里没有的才是新增违规。
  #
  # 基线已存在的 SQLite 专有语法（git grep a383bd2 实测）：
  #   pragma_table_info / pragma_index_info / sqlite_master / sqlite_sequence
  BASELINE_SQLITE="pragma_table_info pragma_index_info pragma_index_list sqlite_master sqlite_sequence sqlite_autoindex_"

  # AUTOINCREMENT 只允许出现在 _test.go（构造旧版 schema 用）；
  # 生产代码里出现即为新增违规。
  HIT_FOUND=0
  while IFS= read -r f; do
    [ -z "$f" ] && continue
    [ ! -f "$f" ] && continue
    # 只看代码行，剔除注释行（注释里提到 sqlite 语法是说明性文字）
    CODE_HITS=$(grep -nE "pragma_[a-z_]+|sqlite_[a-z_]+|AUTOINCREMENT" "$f" 2>/dev/null \
      | grep -vE "^[0-9]+:\s*(//|\*|/\*)")
    if [ -z "$CODE_HITS" ]; then
      continue
    fi
    NEW_HITS=""
    while IFS= read -r hit; do
      [ -z "$hit" ] && continue
      for tok in $(printf '%s' "$hit" | grep -oE "pragma_[a-z_]+|sqlite_[a-z_]+|AUTOINCREMENT"); do
        if [ "$tok" = "AUTOINCREMENT" ]; then
          # 测试文件允许
          case "$f" in *_test.go) continue ;; esac
          NEW_HITS="${NEW_HITS}${hit}"$'\n'
          continue
        fi
        # 基线已存在的语法 → 沿用既有模式，不判违规
        case " $BASELINE_SQLITE " in
          *" $tok "*) ;;
          *) NEW_HITS="${NEW_HITS}${hit}"$'\n' ;;
        esac
      done
    done <<< "$CODE_HITS"
    if [ -n "$NEW_HITS" ]; then
      HIT_FOUND=1
      echo "         $f:"
      printf '%s' "$NEW_HITS" | sed 's/^/             /'
    fi
  done <<< "$CHANGED_GO"

  if [ "$HIT_FOUND" -eq 0 ]; then
    pass "STATIC-04 本批次未引入基线中没有的 SQLite 专有语法（沿用既有 pragma/sqlite_master 模式）"
  else
    fail "STATIC-04 本批次引入了基线中不存在的 SQLite 专有语法（会锁死 MySQL/PostgreSQL 迁移路径）"
  fi
fi

# ---------------------------------------------------------------------------
# STATIC-05  三处成对集合差
# ---------------------------------------------------------------------------
echo ""
echo "---------------------------------------------------------------------------"
echo " STATIC-05  handlers → server.go 路由 → 前端调用 三处集合差"
echo "---------------------------------------------------------------------------"

# --- 第一层：internal/handlers 里定义的导出函数 ---
grep -rhoE "^func [A-Z][A-Za-z0-9_]*\(" internal/handlers/*.go 2>/dev/null \
  | sed -E 's/^func //; s/\($//' | sort -u > "$TMP_DIR/handlers.txt"

# --- 第二层：server.go 中路由实际引用的 handler ---
awk -F'\t' '{print $5}' "$TMP_DIR/routes.txt" | sed 's/^handlers\.//' | sort -u > "$TMP_DIR/routed.txt"

# --- 第二层反向：路由引用了但 handler 不存在（必须为空）---
ROUTE_ORPHAN=$(comm -13 "$TMP_DIR/handlers.txt" "$TMP_DIR/routed.txt")
ROUTE_ORPHAN_COUNT=$(printf '%s' "$ROUTE_ORPHAN" | grep -c . )
if [ "$ROUTE_ORPHAN_COUNT" -eq 0 ]; then
  pass "STATIC-05 第二层↔第一层：server.go 路由引用的 handler 全部存在（$(( $(wc -l < "$TMP_DIR/routed.txt" | tr -d ' ') )) 个）"
else
  fail "STATIC-05 server.go 路由引用了不存在的 handler："
  printf '%s\n' "$ROUTE_ORPHAN" | sed 's/^/         /'
fi

# --- 第一层反向：定义了但没有任何路由引用（仅报告，非 FAIL）---
HANDLER_UNUSED=$(comm -23 "$TMP_DIR/handlers.txt" "$TMP_DIR/routed.txt")
HANDLER_UNUSED_COUNT=$(printf '%s' "$HANDLER_UNUSED" | grep -c . )
info "定义了但未被任何路由引用的 handler：$HANDLER_UNUSED_COUNT 个（部分为内部辅助函数，属正常）"
printf '%s\n' "$HANDLER_UNUSED" | sed 's/^/         /'

# --- 第三层：前端实际请求的路径 ---
# 必须同时捕获两种写法：
#   (a) 静态单引号：client.get('/config')
#   (b) 模板字符串：client.get(`/stocks/${code}/kline`)
# (b) 里的 ${...} 动态段要归一成通配符，才能与后端的 :param 对上；
#     同时剥离查询串（?...），因为后端集合里只有路径。
{
  grep -oE "(apiService\.)?client\.(get|post|put|delete)\('[^']*'" frontend/src/services/wails-bridge.js 2>/dev/null
  grep -oE "(apiService\.)?client\.(get|post|put|delete)\(\`[^\`]*\`" frontend/src/services/wails-bridge.js 2>/dev/null
  grep -oE "this\.client\.(get|post|put|delete)\('[^']*'" frontend/src/services/api.js 2>/dev/null
} | sed -E "s/.*(get|post|put|delete)\('//; s/'$//" \
  | sed -E "s/.*(get|post|put|delete)\(\`//; s/\`$//" \
  | sed 's#^/api/v1##' \
  | sed -E 's#\$\{[^}]*\}#*#g' \
  | sed 's#?[^ ]*$##' \
  | sort -u > "$TMP_DIR/fe_paths.txt"

# --- 第二层：server.go 注册的路径（去掉 /api/v1 前缀与参数段，便于比对）---
awk -F'\t' '{print $4}' "$TMP_DIR/routes.txt" \
  | sed 's#^/api/v1##' \
  | sed -E 's#:[a-zA-Z_]+#*#g' | sed 's#//*#/#g' | sed 's#/$##' | sort -u > "$TMP_DIR/server_paths.txt"

# 前端路径同样归一（去掉末尾 / 与参数段）
sed -E 's#:[a-zA-Z_]+#*#g' "$TMP_DIR/fe_paths.txt" \
  | sed 's#//*#/#g' | sed 's#/$##' | sort -u > "$TMP_DIR/fe_paths_norm.txt"

FE_PATH_COUNT=$(wc -l < "$TMP_DIR/fe_paths_norm.txt" | tr -d ' ')
SERVER_PATH_COUNT=$(wc -l < "$TMP_DIR/server_paths.txt" | tr -d ' ')
info "前端请求路径 $FE_PATH_COUNT 条；后端注册路径 $SERVER_PATH_COUNT 条"

# 前端调了但后端没有 → 功能不可达（012 批次血泪的真正形态）
FE_MISSING=$(comm -23 "$TMP_DIR/fe_paths_norm.txt" "$TMP_DIR/server_paths.txt")
FE_MISSING_COUNT=$(printf '%s' "$FE_MISSING" | grep -c . )

# --- 基线差集：本批次**新引入**的不可达才算回归 ---
#
# 判定口径（关键）：本项目 Web 端长期存在「桌面端有、Web 端未接线」的存量欠账
# （013 批次审计已登记：财联社/行业/TDX/复盘·盘前/币安/概念资金流/… 共 24 项）。
# 静态检查若把存量欠账也算 FAIL，就没有可执行的结论了。
#
# 因此这里做**基线差集**：用修复前基线的 server.go + 前端文件算出基线的不可达集合，
# 只有「当前不可达 - 基线不可达」这部分是本批次引入的回归，才判 FAIL。
# 基线既有的不可达单独列出，作为欠账清单输出（不判 FAIL，但必须可见）。
if [ "$FE_MISSING_COUNT" -eq 0 ]; then
  pass "STATIC-05 第三层↔第二层：前端请求的路径在后端全部有路由落地（不可达风险 0）"
  : > "$TMP_DIR/new_missing.txt"
else
  # 取基线文件
  BASE_OK=1
  git show "$BASE_COMMIT:internal/webserver/server.go" > "$TMP_DIR/base_server.go" 2>/dev/null || BASE_OK=0
  git show "$BASE_COMMIT:frontend/src/services/wails-bridge.js" > "$TMP_DIR/base_bridge.js" 2>/dev/null || BASE_OK=0
  git show "$BASE_COMMIT:frontend/src/services/api.js" > "$TMP_DIR/base_api.js" 2>/dev/null || BASE_OK=0

  if [ "$BASE_OK" -eq 0 ]; then
    fail "STATIC-05 有 $FE_MISSING_COUNT 条前端请求路径在后端找不到对应路由（功能不可达）："
    printf '%s\n' "$FE_MISSING" | sed 's/^/         /'
    info "（基线 $BASE_COMMIT 取用失败，无法做基线差集，以上按新增回归处理）"
  else
    # 基线后端路由路径
    BASE_ROUTES="$TMP_DIR/base_routes.txt"
    python3 "$SCRIPT_DIR/_static_routes.py" "$TMP_DIR/base_server.go" > "$BASE_ROUTES" 2>/dev/null
    tr -d '\r' < "$BASE_ROUTES" > "$BASE_ROUTES.tmp" && mv "$BASE_ROUTES.tmp" "$BASE_ROUTES"
    awk -F'\t' '{print $4}' "$BASE_ROUTES" | sed 's#^/api/v1##' \
      | sed -E 's#:[a-zA-Z_]+#*#g' | sed 's#//*#/#g' | sed 's#/$##' | sort -u > "$TMP_DIR/base_server_paths.txt"

    # 基线前端请求路径
    {
      grep -oE "(apiService\.)?client\.(get|post|put|delete)\('[^']*'" "$TMP_DIR/base_bridge.js" 2>/dev/null
      grep -oE "(apiService\.)?client\.(get|post|put|delete)\(\`[^\`]*\`" "$TMP_DIR/base_bridge.js" 2>/dev/null
      grep -oE "this\.client\.(get|post|put|delete)\('[^']*'" "$TMP_DIR/base_api.js" 2>/dev/null
    } | sed -E "s/.*(get|post|put|delete)\('//; s/'$//" \
      | sed -E "s/.*(get|post|put|delete)\(\`//; s/\`$//" \
      | sed 's#^/api/v1##' \
      | sed -E 's#\$\{[^}]*\}#*#g' \
      | sed 's#?[^ ]*$##' \
      | sed -E 's#:[a-zA-Z_]+#*#g' | sed 's#//*#/#g' | sed 's#/$##' | sort -u > "$TMP_DIR/base_fe_paths.txt"

    # 基线不可达集合 / 当前不可达集合 / 差集
    comm -23 "$TMP_DIR/base_fe_paths.txt" "$TMP_DIR/base_server_paths.txt" > "$TMP_DIR/base_missing.txt"
    comm -23 "$TMP_DIR/fe_paths_norm.txt" "$TMP_DIR/server_paths.txt" > "$TMP_DIR/cur_missing.txt"
    comm -23 "$TMP_DIR/cur_missing.txt" "$TMP_DIR/base_missing.txt" > "$TMP_DIR/new_missing.txt"
    comm -13 "$TMP_DIR/cur_missing.txt" "$TMP_DIR/base_missing.txt" > "$TMP_DIR/fixed_missing.txt"

    # grep -c 在多文件场景会输出 "文件:计数"，这里用 wc -l 更稳
    NEW_COUNT=$(wc -l < "$TMP_DIR/new_missing.txt" | tr -d ' ')
    BASE_MISS_COUNT=$(wc -l < "$TMP_DIR/base_missing.txt" | tr -d ' ')
    FIXED_COUNT=$(wc -l < "$TMP_DIR/fixed_missing.txt" | tr -d ' ')

    if [ "$NEW_COUNT" -eq 0 ]; then
      pass "STATIC-05 本批次未引入新的「前端调用无后端路由」不可达问题（新增 0 条）"
      if [ "$FIXED_COUNT" -gt 0 ]; then
        info "本批次顺带修复了 $FIXED_COUNT 条基线既有的不可达路径："
        sed 's/^/             /' "$TMP_DIR/fixed_missing.txt"
      fi
    else
      fail "STATIC-05 本批次引入了 $NEW_COUNT 条新的「前端调用无后端路由」不可达问题："
      sed 's/^/         /' "$TMP_DIR/new_missing.txt"
    fi

    if [ "$BASE_MISS_COUNT" -gt 0 ]; then
      info "基线既有不可达路径 $BASE_MISS_COUNT 条（013 批次已登记的接线欠账，非本批次引入）："
      sed 's/^/             /' "$TMP_DIR/base_missing.txt" | head -40
      if [ "$BASE_MISS_COUNT" -gt 40 ]; then
        info "             ...（其余 $((BASE_MISS_COUNT - 40)) 条略）"
      fi
    fi
  fi
fi

# 后端有路由但前端没调（仅报告：可能是给外部客户端用的 API）
SERVER_UNUSED=$(comm -13 "$TMP_DIR/fe_paths_norm.txt" "$TMP_DIR/server_paths.txt")
SERVER_UNUSED_COUNT=$(printf '%s' "$SERVER_UNUSED" | grep -c . )
info "后端有路由但前端未直接调用的路径：$SERVER_UNUSED_COUNT 条（可能是 CLI/外部客户端专用，非缺陷）"

# --- bridge 导出函数名 vs 路由 handler 名（函数名口径，仅报告）---
grep -oE "^export function [A-Za-z0-9_]+" frontend/src/services/wails-bridge.js 2>/dev/null \
  | sed 's/export function //' | sort -u > "$TMP_DIR/bridge.txt"
BRIDGE_COUNT=$(wc -l < "$TMP_DIR/bridge.txt" | tr -d ' ')
BRIDGE_NOT_ROUTED=$(comm -23 "$TMP_DIR/bridge.txt" "$TMP_DIR/routed.txt")
BRIDGE_NOT_ROUTED_COUNT=$(printf '%s' "$BRIDGE_NOT_ROUTED" | grep -c . )
info "bridge 导出 $BRIDGE_COUNT 个函数，其中 $BRIDGE_NOT_ROUTED_COUNT 个在 server.go 无同名路由"
info "（口径说明：bridge 的 Web 分支常把多个桌面端函数合并到同一路径，故同名缺失不等于不可达；"
info "  真正的不可达判据是上面的「前端路径 ↔ 后端路由」集合差）"

# ---------------------------------------------------------------------------
echo ""
echo "==========================================================================="
if [ "$FAILED" -eq 0 ]; then
  echo " 静态检查结论：全部通过（STATIC-01 ~ STATIC-05）"
  echo "==========================================================================="
  exit 0
else
  echo " 静态检查结论：存在 FAIL 项"
  echo "==========================================================================="
  exit 1
fi
