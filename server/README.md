# GitHub Token 检查

使用 GitHub 个人访问令牌（PAT），设置环境变量 `GITHUB_TOKEN`，在 `server` 目录运行：

```text
go run ./cmd/check-token -owner OWNER -repo REPOSITORY
```

不要把令牌放在命令参数、源代码或聊天中。只读检查验证令牌身份、仓库和 Actions 运行记录能否访问；公开仓库即使没有相应授权也可能可读。HTTP 403 或 404 可能表示权限、仓库名称、组织策略等问题，不能仅凭状态码确定原因。

默认不会触发构建，不能验证 Actions 写权限。要实际验证写权限，先自行在仓库配置支持 `workflow_dispatch` 且接收 `app_id`、`app_name` 和 `app_url` 的工作流，再显式运行：

```text
go run ./cmd/check-token -owner OWNER -repo REPOSITORY -dispatch -workflow android.yml -ref main -app-id com.example.app -app-name Example -app-url https://example.com
```

此命令会真正触发工作流，可能消耗构建额度或产生其他工作流副作用。运行成功仅证明本次触发被接受，不代表构建成功。请求失败或超时时，工作流仍可能已经启动；重试前请检查 GitHub。使用细粒度 PAT 时，Actions 需要读写权限，并允许访问目标仓库。
