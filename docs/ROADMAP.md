# godoku 兼容性路线图

本项目以 PHP 版 DokuWiki（<https://github.com/dokuwiki/dokuwiki>）为基准，目标是在三个层面做到字节级兼容：

1. 文件存储兼容
2. Web 页面渲染兼容
3. Web API 兼容

每个层面都通过 “PHP 原版生成 golden fixture → Go 实现逐字节对比” 的方式推进，避免凭猜测实现。

## 阶段 0：基础骨架（已完成）

- [x] 初始化仓库与远程仓库
- [x] Go module + 共享领域接口（`internal/wiki`）
- [x] 团队分工与并行开发分支

## 阶段 1：文件存储兼容（分支 `agent/storage`）

- [x] `cleanID` / `wikiFN` 路径规则对齐
- [x] `wiki.Store` 实现（读/写/列表/存在性）
- [x] `data/meta/*.meta` PHP serialize 格式读写
- [x] attic / locks 兼容
- [x] 基于原版 `_test` 用例与真实数据目录的测试

## 阶段 2：语法解析与 XHTML 渲染（分支 `agent/parser`）

- [x] 标题、粗体/斜体/下划线/等宽
- [x] 列表、引用、表格、水平线、换行
- [x] 内部链接 / 外部链接 / interwiki / email
- [x] 媒体语法 `{{...}}`、代码块
- [x] 基于 PHP 原版渲染器生成的 golden fixture 对比测试

## 阶段 3：远程 API（分支 `agent/api`）

- [x] XML-RPC 端点 `/lib/exe/xmlrpc.php`
- [x] JSON-RPC 端点 `/lib/exe/jsonrpc.php`
- [x] 核心方法：`wiki.getVersion`、`wiki.getRPCVersionSupported`、`dokuwiki.getPage/PutPage` 等
- [x] 与 PHP 原版响应逐字节对比

## 阶段 4：Web 页面与模板（分支 `agent/web`）

- [x] `doku.php?id=...` 页面展示（`do=show`）
- [x] 默认 `dokuwiki` 模板外层 HTML 结构
- [x] 静态资源（CSS/JS/图片）路径与 MIME
- [x] 基于真实 PHP 页面输出的 golden fixture 对比

## 阶段 5：认证、统一配置与集成（分支 `impl3/integration` 及并行层分支）

- [x] `wiki.Auth` 实现：`auth_isMember`、`auth_aclcheck_cb`、`WhoAmI`、PHP `PassHash`、
      cookie 加解密、用户管理（createUser/deleteUsers/login/logoff）
- [x] 用 PHP `inc/auth.php` 生成 golden 值，Go 测试逐条比对
- [x] 统一 `site.Config`（`internal/site`）：baseURL/siteURL/title/version/lang/direction/
      template/start/toc 阈值/fnencode/useslash/deaccent/securitysalt/remote/remoteuser/
      recent/useheading/sitemap/assetsDir 贯穿 cmd→adapters→各层
- [x] PHP 默认值对齐：`remote=0`、`remoteuser='!!not set!!'`、`recent=20`、
      `useheading=0`、`sitemap=0`；`securitysalt` 为空时由 auth 层读取
      `data/meta/_htcookiesalt2`；`version` 默认由构建信息生成
- [x] `ParserRenderer` 使用 `wiki.RenderContext` 的 per-request PageID，不再写死 start page；`Render` 保留 TOC/Info
- [x] `WebStore` 用 `wiki.Store.PageInfo` 一次取 mtime，消除 TOCTOU；传递 IDConfig
- [x] cmd/godoku 全 flag 化（含 `-recent`/`-useheading`/`-sitemap`/`-metadir`/`-version`），启动时校验配置
- [x] server 请求入口用 `wiki.Auth.RestorePrincipalFromRequest` 恢复 cookie/REMOTE_USER principal 并写入 context；
      `api.Config.Superuser`/`IsAdmin` 由 server 传递，admin gate 生效
- [x] `feed.php` 与各 `lib/exe/*.php` 路由到 web/API handler；`FeedRecent`/`UseHeading`/`Sitemap` 从 site.Config 传递
- [x] CI 检出 `dokuwiki/dokuwiki` 参考仓库、安装 PHP 扩展、设置 `GODOKU_REF_ROOT`/`GODOKU_REF_DATA`，集成测试缺数据时 `t.Fatal`，禁止 silent skip
- [x] 端到端测试经 cmd 的 mux 发 Web+API 请求，逐字节比对 golden：页面视图、XML-RPC/JSON-RPC、
      putPage 后 meta/changelog、版本历史顺序、admin createUser、REMOTE_USER 登录页面、fetch.php 资源引用、clean URL
- [x] 本轮集成接线（fix4/integration）：MediaExists 从 `wiki.Store.MediaInfo` 注入生产渲染；
      `site.Config.PluginDir` + `-plugins` flag 驱动真实 `~~INFO:syntaxplugins~~` 插件列表；
      每次渲染独立 parser 实例 + `SetFootnoteStart(1)` 消除脚注跨请求漂移；新增端到端测试。
- [ ] 逐条消化 `docs/KNOWN_GAPS.md` 与各层 `KNOWN_GAPS.md` 的剩余差距（CSS/JS 压缩、插件 action、
      搜索片段窗口、media 上传钩子、解析器模式/语言覆盖、外部 feed 实时抓取等）

> 各分支完成度与已知差距以对应包内的 `KNOWN_GAPS.md` 及 `docs/KNOWN_GAPS.md` 为准。
> 诚实记录差距优先于宣称兼容；当前不能保证对任意 DokuWiki 站点完全即插即用。
