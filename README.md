# 应用管理与移动端构建

Go/PostgreSQL 后台管理应用和域名，Vue 界面可触发 GitHub Actions 并查看构建状态；安卓使用 Kotlin WebView，iOS 使用 Swift WKWebView。

## 域名分发与无感切换

安装包内只固定一个**分发域名**（`DISTRIBUTION_URL`），不写业务域名。每次启动时客户端向分发域名请求 `GET /api/v1/apps/<包名>/config`，拿到 Ed25519 签名配置后校验签名、包名、有效期和版本，再直接加载第一个域名。因此换域名只需在后台改配置，用户下次启动即生效，启动过程没有可见的跳转。

- 校验失败、断网或分发域名不可用时，回退到上次成功缓存的配置；从未成功过则用构建时写入的 `app_url`。
- 缓存配置也失效时显示错误页，不会加载未经验证的域名。
- 主文档加载失败会按顺序尝试下一个域名，全部失败才显示错误页。
- 切换时保留路径和查询串；POST 请求体无法重放，页面会重新加载。
- 版本号单调递增，旧配置无法回滚覆盖新配置。

分发域名本身要长期稳定，建议单独域名并做好多线路冗余；它一旦不可用，只能靠缓存和 `app_url` 兜底。

## GitHub Actions

在私有仓库中启用 Actions，在仓库默认分支上运行对应的手动工作流：

- `Android debug APK`：Ubuntu + Android SDK + Gradle，产出 debug 签名 APK。
- `iOS unsigned IPA`：macOS + Xcode，产出未签名 IPA；普通 iPhone 不能直接安装，需另行签名和符合设备安装条件。

两项工作流都需要填写 `app_id`（例如 `com.example.app`）、`app_name`、HTTPS `app_url`、`config_url` 和 `config_public_key`。`app_url` 是分发接口不可用时的兜底地址，`config_url` 是分发域名，`config_public_key` 由 `go run ./cmd/public-key` 导出。它们仅适合放入非机密配置。构建完成后从对应 Actions 运行的 Artifacts 下载，保留 7 天。

安卓 debug 签名仅供测试，不适用于正式发布；不同运行环境的 debug 密钥可能不同，后续 APK 不保证能够覆盖安装。iOS 的签名、TestFlight 和正式发布尚未实现。

工作流使用固定 Gradle 和 Android 构建插件版本，GitHub 托管环境和 Xcode 则使用当前 runner 版本。Android 示例已在本机编译；未进行真机安装。iOS 尚未编译，两个 GitHub 工作流均未实际运行。

## Linux 后台

准备 PostgreSQL、Go 和 Node.js，创建一个独立数据库，并以安全方式设置以下环境变量：

| 变量 | 用途 |
| --- | --- |
| `DATABASE_URL` | PostgreSQL 连接串 |
| `ADMIN_USERNAME` | 管理员用户名 |
| `ADMIN_PASSWORD_HASH` | 管理员 bcrypt 哈希 |
| `JWT_SECRET` | 至少 32 个随机字节的 Base64 |
| `CONFIG_SIGNING_SEED` | 32 个随机字节的 Base64；持久保存，勿随意更换 |
| `GITHUB_OWNER`、`GITHUB_REPO`、`GITHUB_TOKEN`、`GITHUB_REF` | 要构建的仓库、具有 Actions 读写权限的 PAT 和分支名；四项同时设置 |
| `DISTRIBUTION_URL` | 分发域名，例如 `https://dist.example.com`；配置 GitHub 构建时必填 |
| `LISTEN_ADDR` | 可选，默认 `:8080` |

在 `server` 目录运行 `go run ./cmd/hash-password`，按提示输入密码，安全保存输出的哈希。随机值可分别使用 `openssl rand -base64 32` 生成。不要将密码、令牌、数据库连接串或签名种子提交到仓库。设置环境变量后在 `server` 目录运行 `go run ./cmd/server`；程序会初始化所需表。数据库账号需具备创建和修改表的权限。

在 `admin` 目录运行 `npm ci` 和 `npm run build`，通过 HTTPS 反向代理托管 `admin/dist`，并将同源 `/api/` 转发到后台。后台不提供静态文件。请自行配置 TLS、访问控制、数据库备份及服务进程管理；当前未提供 Compose 配置。登录限速按直接连接的 IP 计算，反向代理后的请求可能共享限额。

`DISTRIBUTION_URL` 必须指向本服务对外可访问的 HTTPS 地址，且与 `/api/v1/apps/<包名>/config` 同源；客户端按该地址拼接路径。分发域名建议与后台管理域名分开，避免管理入口变更影响已安装应用。

仓库默认分支须包含两个工作流并启用 Actions。构建记录保存在数据库中，状态从 GitHub 查询；产物链接跳转 GitHub，下载者需有相应仓库权限。若提交失败、超时或结果未知，构建仍可能已启动，请先检查 GitHub，**不要盲目重试**。更换构建仓库后旧记录可能无法查询，请保留原仓库信息。

## Token 检查

参见 [Token 检查说明](server/README.md)。不要提交或在聊天中发送 token、签名证书、私钥或密码。
