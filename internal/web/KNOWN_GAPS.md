# Web 层实现状态

本包实现 DokuWiki 默认 `dokuwiki` 模板的 HTTP 层：页面展示、37 个 action、
静态资源与 PHP 兼容的生成器端点。验证方式是用 PHP `php -S` 抓取 golden
页面，Go 输出经 `NormalizeHTML` 后逐字节比较。

## 已实现

- **完整 action 分派**（`act_clean` + `ActionRouter` 对应的 37 个 action）。
  查看/编辑/历史/站点/导出/用户/管理/媒体/插件全部有真实实现，没有 501。
  未知 action 按 PHP 行为输出 `Action unknown` 消息并回落到 show。
- **canonical URL**：按 `inc/template.php:329-334` 从请求 Host、
  `X-Forwarded-Proto`、`X-Forwarded-Host` 和配置 BaseURL/SiteURL 推导；
  首页 canonical 使用 DOKU_URL。
- **静态资源**：`internal/web/testdata/assets/lib` 嵌入完整的 DokuWiki
  `lib/` 树（PHP 源文件被排除，端点由 Go 实现）。`-assets` 参数指向包含
  `lib/` 的 DokuWiki 根目录。资源穿越防护拒绝 `%2e%2e` 和符号链接逃逸。
- **CSS/JS 动态生成（差距 #1 已修）**：`css.php`/`js.php`/`jquery.php`
  不再返回冻结字节。`jquery.php` 动态拼接 `jquery.min.js` +
  `jquery-ui.min.js` 并剥离 source map，已与 PHP golden **逐字节一致**。
  `css.php` 读取 style.ini 的 `[stylesheets]`/`[replacements]`、按
  screen/all/print/speech（或 `s=feed`）拼装核心、插件、模板与用户样式，
  替换 LESS 变量、编译嵌套规则、压缩并内嵌小图片；`js.php` 拼装核心脚本、
  插件脚本、按配置注入 `DOKU_BASE`/`DOKU_TPL`/`DOKU_COOKIE_PARAM`/`LANG`，
  再做 JS 压缩。缓存键由实际文件 mtime 和配置推导，`tseed` 变化不改变
  输出（与 PHP 一致），主题/插件配置变化会重新拼装。
- **用户/ACL 后端（差距 #2 已修）**：`login`/`logout`/`register`/
  `resendpwd`/`profile`/`profile_delete`/`subscribe`/`authtoken`/`admin`
  全部接入 `wiki.Auth`（Foundation 2 的 CreateUser/DeleteUsers/Login/
  Logoff 已实现，密码使用带随机盐的 SHA-256 并持久化到 users.auth.php）。
  ACL 通过 `CheckAccess` 在页面渲染和受限 action 上判定；无后端时保留
  PHP 默认配置的“未启用”提示。
- **邮件（差距 #3 已修）**：`profile_delete`/`resendpwd`/`register` 通过
  `MailConfig` 支持 SMTP（可选 STARTTLS/认证）和 sendmail 两种传输；
  未配置传输时返回 PHP 等价的 `Unable to send mail` 错误提示，由调用方
  以 `html_msgarea` 显示。
- **feed.php 动态（差距 #4 已修）**：每次请求读取
  `data/meta/_dokuwiki.changes`，按 `?type=rss/rss1/rss2/atom/atom1`、
  `?ns=`、`?num=` 动态生成 RSS 1.0/2.0 与 Atom 0.3/1.0。默认 RSS、
  `num=1`、`ns=wiki`、`type=atom` 与 PHP golden 在归一化时间戳后
  **逐字节一致**（`TestFeedDynamicGolden`）。
- **插件 action（差距 #5 已修）**：扫描 `lib/plugins/<name>/action.php`
  发现并加载 action 组件（等价 `plugin_load('action', $name)`）；无插件
  注册时输出 PHP 等价的 `Failed to handle action: <name>`。
- **sidebar 命名空间递归（差距 #6 已修）**：`page_findnearest()` 完整
  实现为从当前页命名空间逐级向上查找 `<ns>:sidebar`，最后回落到根
  `sidebar`；`TestSidebarNamespaceInheritance` 覆盖多层继承与根回落。
- 其余既有能力：cleanID/idfilter、hsc、editor/日期、breadcrumbs、robots、
  HTTP 头、写操作 POST 校验、F2 section edit、F8/F9 clean URL、模板
  msgarea/logo/favicon/license 差异等保持不变。

## Golden 测试

- `TestTemplateOuterShell`、`TestFullChainGolden`、`TestActionGolden`：
  模板外层、完整链路和编辑表单结构。
- `TestJQueryDynamicGolden`：jquery.php 与 PHP golden 逐字节比较。
- `TestFeedDynamicGolden`：四种 feed 变体归一化时间戳后逐字节比较。
- `TestCSSJSDynamicNotFrozen`：断言 CSS/JS 由源文件动态拼装，主题变化
  会改变输出；并校验 media-type 标记与 DOKU/LANG 注入。
- `TestSidebarNamespaceInheritance`：多层命名空间继承边界。
- `NormalizeHTML` 只归一化审计确认易变的字段：tseed、taskrunner 时间戳、
  section edit rev、`<time datetime>` 与可见日期。canonical 和 editor
  不归一化，避免在测试中掩盖真实 bug。

## 仍存在的限制（诚实记录）

1. **CSS/JS 压缩实现是 LESS/JSStrip 的子集**：默认配置下输出在结构上与
   PHP 一致（相同的媒体段、源顺序、变量替换与 DOKU/LANG 注入），但不是
   逐字节一致——PHP 使用完整的 Lessc 与 JSStrip 压缩器，本实现用较轻量的
   `compileLess`/`compressCSS`/`compressJS`。`TestCSSJSDynamicNotFrozen`
   采用归一化与结构断言而非逐字节比较。
2. **插件 action 为注册表模式**：可以加载/发现 `action.php` 组件，但
   第三方 PHP 插件代码无法在 Go 进程中执行；只有内置注册表里的 action
   能产生插件输出，其余报告 PHP 等价的未处理消息。
3. **邮件发送依赖外部传输**：未提供 SMTP/sendmail 时不实际投递，只返回
   PHP 等价错误提示；这与 PHP 参考环境（无 MTA）的行为一致。
 4. **diff 为可行的 LCS 行级差异**：已实现真实 LCS 行级 diff、diffoptions、
    版本选择与 "no way to compare" 提示；PHP 的 `WordLevelDiff` 会在词级
    插入 `<wbr>` 软换行，本实现按整行输出，因此不是逐字节一致。
 5. **export_xhtml 仅输出 body**：`export_xhtmlbody` 与 PHP 逐字节一致（纯
    body）；`export_xhtml` 的最小 HTML 外壳尚未实现，当前同样只输出 body。
 6. **订阅/令牌状态为进程内存**：`wiki.Store`/`wiki.Auth` 没有订阅与令牌的
    持久化接口，POST 会在当前进程产生真实状态变化与确认消息，但不写入
    `data/meta/*.subscribers` 或用户配置文件。
 7. **静态资源细节**：`manifest.php` 与 `taskrunner.php` 已在 fix5/integration
    做到与 PHP 逐字节一致；`css.php` 现解析 style.ini 的 `@ini_*` 变量、去掉
    `;;`、做基本空白压缩与相邻规则合并，输出约 132 KB（PHP 约 106 KB），
    仍非逐字节一致。跨包 `internal/adapters/integration_test.go`
    仍使用 `reLock` 归一化锁指示器字段（本轮只改 `internal/web/**`，需由
    协调者在其他分支移除）。
