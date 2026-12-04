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

- [ ] `cleanID` / `wikiFN` 路径规则对齐
- [ ] `wiki.Store` 实现（读/写/列表/存在性）
- [ ] `data/meta/*.meta` PHP serialize 格式读写
- [ ] attic / locks 兼容
- [ ] 基于原版 `_test` 用例与真实数据目录的测试

## 阶段 2：语法解析与 XHTML 渲染（分支 `agent/parser`）

- [ ] 标题、粗体/斜体/下划线/等宽
- [ ] 列表、引用、表格、水平线、换行
- [ ] 内部链接 / 外部链接 / interwiki / email
- [ ] 媒体语法 `{{...}}`、代码块
- [ ] 基于 PHP 原版渲染器生成的 golden fixture 对比测试

## 阶段 3：远程 API（分支 `agent/api`）

- [ ] XML-RPC 端点 `/lib/exe/xmlrpc.php`
- [ ] JSON-RPC 端点 `/lib/exe/jsonrpc.php`
- [ ] 核心方法：`wiki.getVersion`、`wiki.getRPCVersionSupported`、`dokuwiki.getPage/PutPage` 等
- [ ] 与 PHP 原版响应逐字节对比

## 阶段 4：Web 页面与模板（分支 `agent/web`）

- [ ] `doku.php?id=...` 页面展示（`do=show`）
- [ ] 默认 `dokuwiki` 模板外层 HTML 结构
- [ ] 静态资源（CSS/JS/图片）路径与 MIME
- [ ] 基于真实 PHP 页面输出的 golden fixture 对比

## 阶段 5：集成

- [ ] 合并各分支到 `main`，解决接口差异
- [ ] 端到端测试：启动 Go 服务，用真实客户端/脚本访问
- [ ] 与 PHP 原版做 diffs，形成兼容性报告
- [ ] 发布首个可用版本

> 各分支完成度与已知差距以对应包内的 `KNOWN_GAPS.md` 为准。诚实记录差距优先于宣称兼容。
