# godoku

用 **Go 语言**重写基于 PHP 的 [DokuWiki](https://github.com/dokuwiki/dokuwiki)，并以完全兼容的方式替换原版。

## 项目目标

本项目是一个 DokuWiki 的 Go 语言重新实现，目标是成为 PHP 版 DokuWiki 的**即插即用替代品**。这里的“兼容”是严格且完整的：

- **Web 页面兼容**：页面渲染效果与 PHP 原版保持一致，力求在 HTML 输出上做到字节级（byte-for-byte）兼容。
- **API 兼容**：Web API 的请求与响应行为与原版一致，同样追求字节级兼容，确保现有客户端无需任何改动即可使用。
- **文件存储兼容**：底层数据目录、页面文件格式与组织方式与 PHP 版 DokuWiki 完全相同，可直接读写原有 data 目录，无需数据迁移。

换言之，已有 DokuWiki 站点可以在不修改前端、插件调用方式以及数据文件的前提下，直接切换由 `godoku` 提供服务。

## 参考项目

- PHP 原版仓库：<https://github.com/dokuwiki/dokuwiki.git>
- 本项目远程仓库：<git@github.com:idealisan/godoku.git>

## 兼容性范围

1. **渲染层**：解析 DokuWiki 语法（wiki markup），生成与 PHP 版一致的 HTML，包括模板、主题与资源引用。
2. **API 层**：兼容 DokuWiki 的 XML-RPC 等 Web API 接口，响应结构与字节内容一致。
3. **存储层**：兼容 `data/pages`、`data/meta`、`data/media`、`data/attic` 等目录结构与文件格式。

> 说明：字节级兼容是长期目标，实现过程中会以原版仓库的实际输出为基准逐步对齐。

## 开发状态

项目初始化中，后续将补充架构设计、构建方式与使用文档。

## License

待定。
