# FlClash-fnos

飞牛原生 FPK，内置 FlClash-web 0.9.5 的 Flutter Web 界面和同版本代理内核。首个构建目标为 x86_64，桌面入口为 `/app/flclash-web/`。套件运行在应用专用账号下，管理接口通过飞牛统一网关提供给管理员。

## 构建

在项目根目录运行以下命令，使用 Python 3、Git、Go 1.27 和 Linux 版 `fnpack`。Web 资源来自固定哈希的 FlClash-web 发布包，Go 后端从固定提交构建并增加私有 Unix Socket 监听。

```sh
python3 upstream/prepare.py
python3 backend/build.py --go go --output .build/flclash-web
(cd gateway && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ../.build/flclash-gateway .)
sh build-fpk.sh "$(command -v fnpack)" .build/flclash-web .build/flclash-gateway upstream/cache/web upstream/cache/licenses
```

构建产物与 SHA-256 校验文件写入 `dist/`。套件图标沿用 [FlClash-web 底图](https://github.com/libzonda/FlClash-web/blob/v0.9.5/overlay/web/icons/Icon-512.png)，右下角使用 `art/fnos-badge.svg`。需要重新生成图标时，可在 fork 中执行 `npm install --prefix fnos/art --no-save --package-lock=false sharp@0.34.5` 和 `node fnos/art/generate-icons.cjs`。

## 安装与运行

下载 [最新 FPK 与 SHA-256 校验文件](https://github.com/Sheopeard/FlClash-fnos/releases/latest)。本地安装包未经飞牛应用中心签名，安装时按系统提示确认。已有版本可直接覆盖升级。

- 应用中心手动安装 `.fpk`，启动后在飞牛桌面打开 **FlClash**。
- 配置和数据库在 `${TRIM_PKGVAR}/data`。进程日志在 `${TRIM_PKGVAR}/run`。
- 普通 HTTP/SOCKS5 代理遵循 FlClash 配置。首版采用普通应用权限，TUN 需要单独的系统网络权限适配与实机验收。
- Flutter 渲染器和地理规则数据随包提供。浏览器仍可按上游机制从 Google Fonts 获取回退字体。

上游源码与许可证见 [FlClash](https://github.com/concord-net/FlClash/tree/v0.9.5)、[FlClash-web](https://github.com/libzonda/FlClash-web/tree/v0.9.5) 与 [Clash.Meta](https://github.com/concord-net/Clash.Meta)。
