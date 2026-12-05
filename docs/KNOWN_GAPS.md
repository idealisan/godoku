# 跨层已知差距汇总（诚实记录）

本文件汇总 godoku 各层尚未消除的、与 PHP DokuWiki 参考实现之间的差异。
状态以各包内 `KNOWN_GAPS.md` 为准；本文件只做跨层索引，避免重复声明兼容。

## 已验证兼容的范围

- **文件存储**：`data/pages`、`data/meta`、`data/media`、`data/attic`、changelog、`media_attic`、
  PHP serialize 元数据、cleanID/wikiFN 路径规则、锁、全文搜索索引（golden 校验）。
- **语法解析/XHTML**：16 个 golden  fixture 逐字节一致；标题、内联格式、列表、表格、媒体、
  代码块/GeSHi、footnote、interwiki、mailguard、typographic 字符等。
- **远程 API**：61 个 `ApiCore`/`LegacyApiCore` 方法全部注册；XML-RPC/JSON-RPC v0/v1/v2、
  错误码/消息、base64、JSON 转义、命名参数映射、HTTP 头（golden 校验）；用户管理、
  全文搜索、媒体修订、跨请求锁、时间方法均已接入真实后端。
- **Web 页面/模板**：37 个 action；canonical URL；静态资源；css.php/js.php/jquery.php 动态生成
  （jquery 逐字节一致，CSS/JS 结构一致）；feed.php 四种变体（归一化时间戳后逐字节一致）；
  用户/ACL/邮件接入；插件 action 注册表；sidebar 命名空间递归；fetch.php 媒体流。
- **认证**：`auth_isMember`/`auth_aclcheck_cb`/`WhoAmI`、PHP `PassHash`（bcrypt）、cookie
  加解密（`_htcookiesalt2`）、用户管理；golden 值由 PHP 生成并逐条比对。
- **严格字节一致性**：`internal/web/strict_parity_test.go` 对 `wiki:welcome`、`wiki:dokuwiki`、
  `no:such:page`、`start` 做零归一化 PHP/Go 逐字节比较（CI 中设置 `GODOKU_REF_ROOT`/`GODOKU_REF_DATA`）。

## 本轮修复（fix5/integration）

- **F2 INFO 插件默认路径**：`site.Config.PluginDirPath()` 现已同时接受
  `-assets <root>` 与 `-assets <root>/lib`，默认指向 `<root>/lib/plugins`；
  未指定 `-plugins` 时 `~~INFO:syntaxplugins~~` 输出真实插件列表（E2E 实测通过）。
- **F1 linkonly 媒体大小**：`adapters.ParserRenderer.Render` 现在把 `wiki.Store.MediaInfo`
  的 `Size`/`Exists` 经 `SetMediaSize` 注入 parser，生产渲染的
  `{{wiki:dokuwiki-128.png?linkonly}}` 正确带出 `(7.7 KB)`。
- **F5 manifest.php**：改用 `phpcompat.EncodeJSON` 输出 PHP 风格 `\/` 转义，
  与 PHP 逐字节一致（已用实测服务 `cmp` 验证）。
- **F6 taskrunner.php**：改为 PHP 的固定 42 字节透明 GIF（含 GCE 透明色索引 0x01），
  与 PHP 逐字节一致（已用实测服务 `cmp` 验证）。
- **F3 CSS/JS 压缩**：css.php 现从 style.ini 注释提取 `@ini_*` 变量并注入 LESS 编译，
  去掉 `;;`、做基本空白压缩与相邻规则合并；CSS 输出从约 228 KB 降到约 132 KB
  （PHP 约 106 KB），结构更接近但仍非逐字节一致。JS 仍为轻量压缩。
- **F4 detail.php**：`<title>` 多行格式、`robots=index,follow`、不输出 keywords
  已按 PHP 详情模板对齐；正文仍是简化的 `<div class="imgdetail">`，未实现
  PHP `tpl_img()` / `tpl_img_meta()` 的完整元数据/引用面板。
- **新增回归测试**：site 测默认 PluginDirPath；adapters 测默认插件列表、linkonly
  媒体大小；web 测 manifest/taskrunner 字节。

## 上一轮修复（fix4/integration）

- **MediaExists 生产接线**：`adapters.ParserRenderer.Render` 现在从 `wiki.Store.MediaInfo`
  注入媒体存在性解析器，替换 parser 的硬编码 golden 媒体表；注入后 parser 不再回退
  到硬编码媒体大小，存在的媒体不再被误判为 `wikilink2`。
- **INFO 插件 PluginDir 接线**：`site.Config.PluginDir` 新增，默认从 `AssetsDir` 推导
  `<root>/lib/plugins`；`adapters.ParserConfig` 与 `ParserRenderer.Render` 将其传给
  parser.Config；`cmd/godoku` 增加 `-plugins` flag。生产 `~~INFO:syntaxplugins~~`
  从真实 `plugin.info.txt` 列表渲染。
- **脚注每请求重置**：`ParserRenderer.Render` 每次请求创建独立 parser 实例并调用
  `SetFootnoteStart(1)`，避免进程级计数器跨请求漂移。
- **端到端测试**：新增三项测试覆盖脚注重置、真实媒体链接与 INFO 插件列表。

## 仍未消除的差距

1. **CSS/JS 压缩非逐字节一致**（web）：PHP 使用完整 Lessc/JSStrip，本实现为轻量
   `compileLess`/`compressCSS`/`compressJS`；默认配置结构上相同，但不是逐字节一致。
2. **插件 action 仅注册表模式**（web）：可发现 `action.php` 组件，但第三方 PHP 插件代码
   无法在 Go 进程执行；只有内置注册表的 action 产生插件输出。
3. **邮件依赖外部传输**（web）：未提供 SMTP/sendmail 时不实际投递，返回 PHP 等价错误提示
   （与无 MTA 的 PHP 参考环境行为一致）。
4. **全文搜索片段窗口**（api）：分数、高亮与查询语义经 PHP golden 校验，但长页面的片段
   上下文窗口可能因 Go rune 扫描与 PHP 字节偏移 `preg_match` 的差异而偏移几个字符。
5. **外部编辑页的搜索结果修订号**（api）：无 changelog 的页面 PHP 用 mtime，而
   `wiki.Store.PageInfo` 可能优先取 changelog 修订号。
6. **Media 上传钩子**（api）：`saveMedia` 已实现扩展名白名单与 `media_contentcheck()`，
   但未实现 PHP 的上传钩子、`media_save()` 重命名策略与大小限制。
7. **Backlinks / media 使用**（api）：基于页面源码与 `.indexed` 标记，而非元数据索引；
   与插件或陈旧元数据共存时可能不同。
8. **`wiki.getPageVersions` 修订顺序**（api）：`wiki.Store.ListRevisions` 与 API 内部的
   `readPageChanges` 均已按 PHP 语义返回 newest-first，但 `sGetPageHistory` 再次反转，
   导致 API 输出为 oldest-first（与 PHP `getRevisions` 相反）。底层 changelog 文件顺序
   （oldest-first）正确，集成测试据此校验；API 顺序待 api agent 修复。
9. **解析器模式与语言覆盖**（parser）：仅输出 XHTML，不暴露 PHP 的指令流（`_test` ParserMode
   测试）；仅默认 `dw` 语法，不支持 Markdown 风味与自定义语法插件；稀有 GeSHi 语言可能不同。
10. **`wiki:syntax` 严格字节测试不适用**：页面内嵌 `{{rss>...}}`，PHP 每次请求实时抓取外部
    feed，PHP 自身连续两次响应字节就不同，故不存在确定性输出。Go 的 RSS 渲染同样是实时抓取
    （`internal/parser/rss.go`），不是冻结快照。
11. **登录态 HTML 字节（F7）**：功能一致（usertools、SVG 图标、logout 入口齐全），但字节不同：
    PHP 显示 `Logged in as: 全名 (用户名)` 而 Go 只显示用户名；图标 SVG 路径不同；
    PHP 的 Log Out 是带 `sectok` 的 GET 链接，Go 是 POST 表单；`<title>`/meta 头部之外的
    缩进与换行也有差异。完整字节对齐需按 PHP `tpl_usertools()` 重写模板。
12. **JS 压缩差异（F3）**：PHP 用 JSStrip，本实现为轻量 `compressJS`，输出约 172 KB vs
    PHP 约 102 KB，非逐字节一致。
13. **JSON-RPC Content-Type 尾随空格（C-3）**：`internal/api/http.go` 的 `serveJSONRPC`
    仍用 `strings.TrimSpace(ct)`，PHP 对 `application/json ` 返回 415。该修复属于 api
    层职责，需由 api agent 处理（与 XML-RPC 侧 F-03 一致）。

## 结论

当前实现对参考 DokuWiki 的**核心路径**已做到逐字节兼容并有 golden/CI 保障，但上述差距意味着
尚不能宣称对任意 DokuWiki 站点（含第三方插件、特殊语法、外部 feed 依赖）完全即插即用。
"全部字节兼容" 或 "完全即插即用" 的表述只适用于上列已验证范围，不能推广到任意站点。
优先按影响面逐条消化差距，每次变更以 PHP 生成的 golden 为准并更新对应 `KNOWN_GAPS.md`。
