# godoku

用 **Go 语言**重写基于 PHP 的 [DokuWiki](https://github.com/dokuwiki/dokuwiki)，并以完全兼容的方式替换原版。

## 项目目标

本项目是一个 DokuWiki 的 Go 语言重新实现，长期目标是尽可能接近 PHP 版 DokuWiki 的即插即用替代品。当前兼容性以
`docs/KNOWN_GAPS.md` 记录的已验证范围为准，尚未做到任意站点完整覆盖：

- **Web 页面兼容**：页面渲染效果与 PHP 原版保持一致，力求在 HTML 输出上做到字节级（byte-for-byte）兼容。
- **API 兼容**：Web API 的请求与响应行为与原版一致，同样追求字节级兼容，确保现有客户端无需任何改动即可使用。
- **文件存储兼容**：底层数据目录、页面文件格式与组织方式与 PHP 版 DokuWiki 完全相同，可直接读写原有 data 目录，无需数据迁移。

对于上列已验证的核心路径，现有数据目录可以直接由 `godoku` 提供服务；第三方插件、特殊语法等场景仍可能存在差距。

## 参考项目

- PHP 原版仓库：<https://github.com/dokuwiki/dokuwiki.git>
- 本项目远程仓库：<git@github.com:idealisan/godoku.git>

## 兼容性范围

1. **渲染层**：解析 DokuWiki 语法（wiki markup），生成与 PHP 版一致的 HTML，包括模板、主题与资源引用。
2. **API 层**：兼容 DokuWiki 的 XML-RPC 等 Web API 接口，响应结构与字节内容一致。
3. **存储层**：兼容 `data/pages`、`data/meta`、`data/media`、`data/attic` 等目录结构与文件格式。

> 说明：字节级兼容是长期目标，实现过程中会以原版仓库的实际输出为基准逐步对齐。

## 项目结构

- `internal/wiki/` — 共享领域类型与接口（`Page`、`Store`、`Renderer`、`Auth`）
- `internal/auth/` — `wiki.Auth` 实现：ACL 检查、成员匹配、WhoAmI
- `internal/site/` — 统一 `SiteConfig`，贯穿 cmd→adapters→各层
- `internal/storage/` — DokuWiki 数据目录的文件格式兼容实现
- `internal/parser/` — wiki 语法解析与 XHTML 渲染
- `internal/api/` — XML-RPC / JSON-RPC 兼容接口
- `internal/web/` — Web 页面与默认模板渲染
- `internal/adapters/` — 把上述各层桥接/组装起来的适配器与集成测试
- `cmd/godoku/` — 可执行 HTTP 服务
- `docs/ROADMAP.md` — 兼容性路线图与分工
- `docs/KNOWN_GAPS.md` — 跨层已知差距汇总

## 开发方式

各兼容层由独立分支并行推进，完成后合并到 `main`：

| 分支 | 职责 |
| --- | --- |
| `agent/storage` | 文件存储与 PHP serialize 元数据格式 |
| `agent/parser` | 语法解析与 XHTML 渲染 |
| `agent/api` | XML-RPC / JSON-RPC 接口 |
| `agent/web` | Web 页面与默认模板 |

兼容性验证统一采用：用 PHP 原版生成 golden fixture，Go 实现逐字节对比。各包中若存在无法精确对齐的部分，会记录在对应 `KNOWN_GAPS.md` 中。

## 构建与测试

```bash
# 本地运行需要参考数据；CI 会自动 checkout dokuwiki/dokuwiki 到 dokuwiki-reference/
export GODOKU_REF_DATA="$PWD/dokuwiki-reference/data"
go build ./...
go test ./...
```

## 运行

```bash
go run ./cmd/godoku \
  -addr :8080 \
  -data /path/to/dokuwiki/data \
  -start wiki:welcome \
  -base-url / \
  -site-url http://localhost:8080/ \
  -lang en \
  -useacl=false \
  -remote-user ''   # 留空以启用远程 API（PHP 默认 '!!not set!!' 为禁用）
```

服务启动后：

- `http://localhost:8080/doku.php?id=wiki:welcome` — 与 PHP 原版兼容的页面视图
- `/lib/exe/xmlrpc.php`、`/lib/exe/jsonrpc.php` — 远程 API 端点

## 开发状态

四个兼容层（存储、解析、远程 API、Web 模板）均已实现；认证层实现 PHP 兼容的
`auth_isMember` / `auth_aclcheck_cb` / `WhoAmI` / PassHash / cookie 加密 / 用户管理。
集成层完成了：

- 统一 `site.Config`：站点配置从 cmd 经 adapters 贯穿到各层；默认值对齐 PHP
  `conf/dokuwiki.php`（`remote=0`、`remoteuser='!!not set!!'`、`recent=20`、
  `useheading=0`、`sitemap=0`、`securitysalt` 为空时读取 `data/meta/_htcookiesalt2`）。
  `version` 默认由 Go 构建信息（VCS revision/date）生成，避免固定 `Git unknown`。
- `cmd/godoku` 全 flag 化（含 `-recent`、`-useheading`、`-sitemap`、`-salt`、
  `-metadir`、`-remote`、`-remote-user`、`-version`），启动时校验配置。
- `ParserRenderer` 使用 per-request `wiki.RenderContext`，`WebStore` 用 `PageInfo` 一次取 mtime。
- server 请求入口用 `wiki.Auth.RestorePrincipalFromRequest` 恢复 principal 并写入
  context（cookie + REMOTE_USER/SSO），web 与 API 层读取同一 context；
  `api.Config.Superuser`/`IsAdmin` 由 server 传递以启用 admin gate。
- 端到端测试经 cmd 的 mux 发 Web + XML-RPC/JSON-RPC 请求，逐字节比对 golden，
  覆盖 putPage 后的 meta/changelog、版本历史顺序、admin createUser、REMOTE_USER
  登录页面、fetch.php 资源引用与 clean URL。
- 本轮修复生产接线：MediaExists 与 MediaSize 由 store 注入、`~~INFO:syntaxplugins~~`
  默认从 `<assets>/lib/plugins` 读取真实插件列表（`PluginDirPath()` 同时接受
  `-assets <root>` 与 `-assets <root>/lib`）、脚注每请求从 1 开始；新增端到端测试
  覆盖真实媒体链接与大小提示、INFO 插件列表与脚注重置。
- 资源生成端点对齐：`manifest.php` 用 `phpcompat.EncodeJSON` 输出 PHP 风格的
  `\/` 转义（与 PHP 逐字节一致）；`taskrunner.php` 返回 PHP 的固定 42 字节 GIF
  （与 PHP 逐字节一致）；`css.php` 解析 style.ini 的 `@ini_*` 变量、去掉 `;;`、
  做基本空白压缩与相邻规则合并（结构更接近 PHP，但仍非逐字节一致）。
  `detail.php` 的 `<title>`/`robots`/`keywords` 已按 PHP 详情模板对齐。
- CI 检出 `dokuwiki/dokuwiki` 参考仓库并设置 `GODOKU_REF_ROOT`/`GODOKU_REF_DATA`，
  安装 PHP 扩展，集成测试缺数据时直接失败，不再静默跳过。

**已知限制**：各层仍有未消除的字节级差距，包括 CSS/JS 压缩非逐字节一致
（PHP 用完整 Lessc/JSStrip，本实现为轻量近似）、登录态 usertools 与 PHP 模板仍有字节差异
（用户显示名、图标 SVG、Log Out 链接形式）、`detail.php` 正文仍是简化模板、
插件 action 仅注册表、全文搜索片段窗口、media 上传钩子、JSON-RPC 的
Content-Type 尾随空格仍被接受（PHP 返回 415）、外部 feed 实时抓取依赖网络等，详见
`docs/KNOWN_GAPS.md` 与各包内 `KNOWN_GAPS.md`。当前尚不能宣称对任意 DokuWiki 站点
完全即插即用。

## 严格 HTML 字节一致性

`internal/web/strict_parity_test.go` 提供**零归一化**的严格测试：分别为每个页面启动全新的 PHP 原版和 Go 服务（相同的 Host、salt、站点配置、时钟），对原始响应体做逐字节比较，任何空白、顺序、转义、种子、class 或内容的差异都会导致失败。

在 CI 中设置 `GODOKU_REF_ROOT`/`GODOKU_REF_DATA` 后，以下页面验证为逐字节相同：`wiki:welcome`、`wiki:dokuwiki`、`no:such:page`、`start`。

`wiki:syntax` 未纳入严格测试：它内嵌 `{{rss>http://slashdot.org/index.rss ...}}`，PHP 每次请求都会实时抓取该外部 feed，**PHP 自己连续两次请求的响应字节就不同**，因此不存在可对齐的确定性输出。

Go 的 RSS 渲染同样是**实时抓取**（`internal/parser/rss.go`，SimplePie 等价的 RDF/RSS2/Atom 解析、按日期倒序、author/date/details 渲染），不是冻结快照。实测：让 PHP 与 Go 抓取同一个固定 feed 时，`wiki:syntax` 的 `<ul class="rss">…</ul>` 区块逐字节相同（已用真实服务验证）。金色测试通过 `Config.FeedFetch` 注入确定性 feed 数据以避免依赖外部网络。

各层的字节级兼容范围与尚未消除的差距详见 `docs/ROADMAP.md` 与各包内的 `KNOWN_GAPS.md`。

## License

待定。
