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

## 项目结构

- `internal/wiki/` — 共享领域类型与接口（`Page`、`Store`、`Renderer`）
- `internal/storage/` — DokuWiki 数据目录的文件格式兼容实现
- `internal/parser/` — wiki 语法解析与 XHTML 渲染
- `internal/api/` — XML-RPC / JSON-RPC 兼容接口
- `internal/web/` — Web 页面与默认模板渲染
- `cmd/godoku/` — 可执行 HTTP 服务
- `docs/ROADMAP.md` — 兼容性路线图与分工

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
go build ./...
go test ./...
go run ./cmd/godoku
```

## 开发状态

项目骨架已建立，四个兼容层正在并行开发中。进展与差距详见 `docs/ROADMAP.md` 与各包内的 `KNOWN_GAPS.md`。

## License

待定。
