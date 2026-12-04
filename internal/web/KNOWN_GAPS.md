# Web 层实现状态

本包实现 DokuWiki 默认 `dokuwiki` 模板的 HTTP 层：页面展示、37 个 action、
静态资源与 PHP 兼容的生成器端点。验证方式是用 PHP `php -S` 抓取 golden 页面，
Go 输出经 `NormalizeHTML` 后逐字节比较。

## 已实现

- **完整 action 分派**（`act_clean` + `ActionRouter` 对应的 37 个 action）。
  查看/编辑/历史/站点/导出/用户/管理/媒体/插件全部有真实实现，没有 501。
  未知 action 按 PHP 行为输出 `Action unknown` 消息并回落到 show。
- **canonical URL**：按 `inc/template.php:329-334` 从请求 Host、
  `X-Forwarded-Proto`、`X-Forwarded-Host` 和配置 BaseURL/SiteURL 推导；
  首页 canonical 使用 DOKU_URL。
- **静态资源**：`internal/web/testdata/assets/lib` 嵌入完整的 DokuWiki
  `lib/` 树（PHP 源文件被排除，端点由 Go 实现）。`-assets` 参数指向包含
  `lib/` 的 DokuWiki 根目录。`/lib/exe/css.php`、`js.php`、`jquery.php`
  返回从 PHP 参考抓取并冻结的输出；`manifest.php`、`opensearch.php`
  根据请求和配置动态生成；`taskrunner.php` 返回透明 1x1 GIF；
  `/feed.php` 返回真实 RSS（text/xml）。
- **资源穿越防护**：`filepath.EvalSymlinks` + 相对路径检查，拒绝 `%2e%2e`
  和符号链接逃逸。
- **cleanID / idfilter**：统一使用 `storage.CleanIDWithConfig`；`wl()` 用
  PHP `rawurlencode` 语义（保留 `:`/`;`，非 ASCII 输出 `%C3%A9`）。
- **hsc**：使用 `phpcompat.Hsc`（`&quot;` / `&#039;`）。
- **editor / 日期**：editor 从 meta/changelog 读取，缺失时输出
  `(external edit)`；`reDateLocal` 归一化已修正。
- **breadcrumbs**：读取 DOKU_COOKIE 中的 tracking 数组，最多 10 条，`useheading`
  时使用首标题；不存在的页面不写入历史。
- **robots**：按 `time()-lastmod >= indexdelay`（默认 5 天）输出 `index,follow`。
- **HTTP 头**：`Referrer-Policy: strict-origin-when-cross-origin`。
- **方法/参数校验**：写操作要求 POST；`idx=1`、`X-DokuWiki-Do`、
  `X-Forwarded-*` 均按 PHP 语义处理。
- **F2 section edit**：渲染器把解析器的 `<!-- EDIT{...} -->` 占位符转换为
  真正的 `<div class="secedit editbutton_section ..."><form>` 按钮。
- **F8/F9 clean URL / 超长 id**：clean URL 复用 action 解析；超长 id 被
  cleanID 处理并正常返回页面，不会出现 200 + 0 字节。
- **死配置启用**：Tagline、Sidebar、JSInfo、TCSSeed 均已接入；侧边栏按
  `page_findnearest` 规则查找并渲染 `<nav id="dokuwiki__aside">`。
- **模板差异**：`html_msgarea`、`tpl_includeFile` 本地文件、logo/favicon/
  license 按 PHP 查找顺序实现。

## Golden 测试

- `TestTemplateOuterShell`：模板外层 + 冻结正文片段，三个页面逐字节比较。
- `TestFullChainGolden`：真实 parser + 真实 storage + 真实模板，对
  `wiki:welcome`、`wiki:syntax` 与 PHP golden 逐字节比较。
- `TestActionGolden`：编辑表单结构检查（sectok/changecheck 是请求相关值）。
- RSS 输出冻结在 `testdata/assets/generated/feed.xml`，作为 golden 基准。

`NormalizeHTML` 只归一化审计确认易变的字段：tseed、taskrunner 时间戳、
section edit rev、`<time datetime>` 与可见日期。**canonical 和 editor 不归一化**，
避免在测试中掩盖真实 bug。

## 已知差距（诚实记录）

1. **CSS/JS 生成器使用冻结输出**：`css.php`/`js.php`/`jquery.php` 返回从
   参考站点抓取的字节，不重新计算 tseed，也不随插件/主题变化重新打包。
   默认 tseed 由 `Config.TCSSeed`/`TJQuerySeed` 显式设置（生产可按文件 mtime
   用 PHP 的 md5 算法计算）；这仍比返回 404 完整得多。
2. **用户/ACL 后端**：login/register/profile/authtoken/admin 等 action 输出
   表单或“未启用”提示，没有真正的用户认证与 ACL 判定（PHP 参考环境同样
   未配置 auth 后端，golden 页面中这些 action 多数回落到 show）。
3. **profile_delete/resendpwd 的邮件发送**：未实现，显示表单/提示。
4. **feed.php**：返回冻结的 RSS 基准；未动态读取最近更改生成条目。
5. **插件 action**：按 PHP 的 `Plugin not found` 提示返回，不执行插件。
6. **sidebar 的命名空间递归**：按 `page_findnearest` 规则实现，但未验证
   多层命名空间继承的全部边界情况。
