# 构建产物仓库与依赖解析服务 项目文档

## 1. 业务目标与真实使用者
本服务面向内部 CI/CD 流水线，提供构建产物仓库与依赖解析能力。真实使用者包括：(1) 发布工程师：上传二进制构建包、登记语义化版本、声明组件依赖、查询版本与下载产物；(2) 构建系统/流水线 Agent：构建完成后自动上传产物，部署前调用依赖解析接口获取安全部署顺序；(3) 运维与平台管理员：依赖健康检查、审计留痕与完整性校验保障交付可信。
业务目标：以 Go 实现统一监听 8080 端口的 API 服务；使用 PostgreSQL 持久化产物与元数据；上传时校验包名格式、semver 版本、sha256 摘要一致性且依赖必须已存在；重复上传同一版本按幂等去重处理；每次上传与元数据变更写入留痕；提供健康检查、上传、下载、版本列表、依赖解析（拓扑排序并检测循环依赖与版本冲突）；交付独立 Dockerfile 支持 linux/arm64 与 linux/amd64 并 EXPOSE 8080，容器可映射宿主机任意端口；附 scripts/smoke_test.sh。

## 2. 核心业务闭环
闭环：流水线完成构建 → 计算 sha256 → POST /artifacts 上传包体与元数据（name/version/dependencies）→ 服务校验包名、semver、摘要一致性与依赖存在性 → 幂等去重写入产物与留痕 → 发布工程师查询 GET /artifacts/{name}/versions 确认版本 → 部署前 POST /resolve 传入目标组件集合 → 服务基于已登记依赖做拓扑排序，检测循环与版本冲突，返回解析顺序 → 流水线按顺序下载 GET /artifacts/{name}/{version}/download 并校验摘要后部署。任何元数据变更均产生只追加的变更记录，支撑审计回溯。

## 3. 实体字段和关系
artifacts：id、name（包名）、version（semver 字符串）、sha256（64 位十六进制摘要）、size（字节）、storage_path、created_at、updated_at。
dependencies：id、artifact_id、dependency_name、dependency_version（或 version_range）、created_at；一个 artifact 可声明多条依赖。
audit_logs：id、entity_type、entity_id、action（upload/update/resolve）、operator、payload、created_at。
关系：artifact 1—N dependency；artifact 1—N audit_log；通过 name+version 唯一定位 artifact；上传时依赖必须已存在并通过版本约束校验。

## 4. 状态流转与约束
产物生命周期：uploaded → available（可下载）。上传校验通过后落盘并置为 available；重复上传同 name+version 且摘要一致幂等返回已有记录；摘要不一致拒绝。元数据变更记录 update 留痕。约束：包名匹配约定正则；版本符合 semver 2.0；依赖必须存在且版本约束可满足；同 name+version 的 sha256 必须一致；下载前必须完成落盘与摘要校验。

## 5. API 输入输出和错误语义
GET /healthz：200 返回健康状态，依赖 DB ping；DB 不可用返回 503。
POST /artifacts：表单/字节流 + name、version、sha256、file、dependencies（可选）。成功 201 返回 artifact 元数据；幂等重复返回 200 且不重复写入。错误：400 包名非法/版本非 semver/请求格式错；409 摘要不一致或同版本摘要不同；422 依赖不存在或版本约束不满足；413 包体超限；500 存储/DB 失败。
GET /artifacts/{name}/{version}/download：200 返回字节流与 X-SHA256；404 不存在；500 读取失败。
GET /artifacts/{name}/versions：200 返回按 semver 排序的版本列表与摘要；404 该 name 无记录。
POST /resolve：请求 {"artifacts":[{"name":"a","version":"1.0.0"}]}；成功 200 返回 {"order":[...]}；409 循环依赖并返回环路径；422 版本冲突；404 依赖缺失；400 请求体非法。
统一错误体：{"error":{"code":"...","message":"..."}}。

## 6. 持久化与变更留存
PostgreSQL 存储 artifacts、dependencies、audit_logs；二进制内容落盘到对象/文件目录，数据库记录 storage_path 与 sha256。所有写入在同一事务内完成：落盘二进制 + 写 artifacts/dependencies + 写 audit_log，失败回滚并清理临时文件。audit_log 只追加不修改，保留 operator、时间与变更摘要。启动时执行幂等迁移。健康检查依赖 DB ping。

## 7. 模块边界
cmd/server：main、配置加载、HTTP 服务装配、优雅退出（启动路径）。internal/config：配置解析。internal/httpapi：路由注册与 handler 参数绑定。internal/artifact：上传、下载、版本列表、幂等领域服务。internal/resolve：依赖解析、拓扑排序、循环与冲突检测。internal/semver：语义化版本解析与比较。internal/digest：sha256 计算校验。internal/store：PostgreSQL 仓储与事务。internal/audit：留痕写入。internal/storage：二进制落盘与读取。internal/httpx：统一错误映射与 JSON 输出。migrations/*.sql：被启动迁移调用。所有模块均被 API、服务或启动路径真实调用。

## 8. 关键测试
版本比较边界（预发布、build metadata、不等长段、1.0.0 与 1.0.0-rc.1）；循环依赖拒绝（a→b→c→a 返回 409 与环路径）；幂等上传（同 name+version 同摘要重复返回成功且无重复记录，不同摘要返回 409）；下载完整性（下载字节与 sha256 一致）；依赖存在性（缺失返回 422）；健康检查（DB 不可用返回 503）；拓扑排序（线性依赖正确顺序，多版本冲突返回 422）。

## 9. 启动冒烟和验收场景
scripts/smoke_test.sh：启动服务 → 等待端口 → GET /healthz 成功 → 上传合法产物 → 重复上传幂等 → 下载并校验 sha256 → 构造循环依赖 resolve 返回 409 → trap 清理进程与临时数据。验收场景：包名非法、非 semver、sha256 不一致、依赖缺失、重复上传、版本列表、resolve 成功顺序、健康检查、容器 EXPOSE 8080 且映射任意宿主机端口可访问。

## 10. 两阶段计划
初始核心版本（阶段一）：非测试 Go 有效代码约 1600–2200 行，生产 .go 文件 18–24 个；交付完整可运行闭环（healthz、上传校验+幂等+留痕、下载、版本列表、resolve、PostgreSQL、双架构 Dockerfile、smoke_test.sh）；不凑代码，所有模块被真实调用。
第一次业务扩写（阶段二）：通过新增真实业务能力完成扩写，非测试 Go 有效代码约 2600–3800 行，生产 .go 文件 28–40 个，满足最终验收（非测试 Go 源码严格大于 2000 且小于 5000 行、非测试 .go 文件严格大于 20 且小于 50 个，测试代码、前端页面及 HTML/JS/CSS 等资源、空行和纯注释均不计入）。新增能力示例（必须真实业务、禁止空实现与死代码）：依赖版本范围解析与冲突求解、产物保留策略与后台清理任务、流式分块上传与大小限制、留痕查询与审计列表 API、按 name 元数据查询、并发上传锁与去重窗口、下载断点续传/重定向、对象存储抽象与目录索引、指标与健康详情端点。每项新增均被 API、服务、后台任务或启动路径真实调用。

代码质量与规模约束：不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。

## 11. 实现状态（第一次业务扩写后）
阶段二已完成，新增的每个能力均被真实业务路径调用：
- 依赖版本范围解析：`internal/semver/range.go` 支持精确版本、`^`/`~`、比较符（`>=`、`<`）、通配（`1.x`、`*`）与复合范围（空格分隔 AND）；`internal/resolve/range_resolve.go` 在解析时选择满足范围约束的最高可用版本。
- 产物保留策略与后台清理：`internal/retention` 按 name 保留最近 N 个稳定版与 M 个预发布版；启动后台定时任务（`RETENTION_INTERVAL`），跳过仍被引用的版本。
- 流式分块上传：`POST /artifacts/{name}/{version}/chunks`、`PUT .../chunks/{index}`、`POST .../complete`；会话持久化到 `upload_sessions` 表，分块临时落盘、完成后整体重排与 sha256 校验，再原子写库。
- 留痕查询与审计列表：`GET /audit` 支持 `entity_type`、`entity_id`、`action`、`operator`、`limit`、`offset` 过滤与分页计数。
- 按 name 元数据查询：`GET /artifacts/{name}` 返回版本列表与最新版本。
- 并发上传锁与去重窗口：`internal/uploadlock` 服务内对 name+version 加锁，使重复并发上传塌缩为一次写入。
- 下载断点续传：`GET .../download` 支持 `Range` 请求（206 部分内容）与 `HEAD` 元数据请求。
- 对象存储抽象与目录索引：`storage.ObjectStore` 接口，`GET /artifacts` 返回全部 blob 目录索引。
- 指标与健康详情：`GET /metrics`（Prometheus 文本）与 `GET /healthz/details`（DB 状态 + 运行时指标）。

当前交付规模：非测试生产 .go 文件 37 个，非测试 Go 有效代码约 3000 行（满足 >2000 且 <5000、文件数 >20 且 <50 的验收约束），测试文件覆盖 semver 范围、保留策略、并发锁、分块上传、下载 Range、配置与指标。
