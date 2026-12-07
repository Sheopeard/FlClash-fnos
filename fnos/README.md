# FlClash-fnos

飞牛原生 FPK，内置 FlClash-web 0.9.5 的原版 Flutter Web 界面和同版本代理内核。构建目标为 x86_64。桌面入口直接打开原版 FlClash，浏览器按能力选择 Wasm 或 JavaScript；静态资源经 Brotli/Gzip 双格式预压缩与版本指纹不可变缓存优化，首屏配备亮/暗自适应原版骨架屏，Go 后端支持开机无头自启，同时保留轻量仪表盘 `/app/flclash-web/dashboard/`。套件运行在应用专用账号下，管理接口通过飞牛统一网关提供给管理员。

轻量仪表盘显示当前代理状态、速率、连接和策略组。策略组切换应用于正在运行的内核，重新应用配置时会恢复配置中保存的选择。首次启动代理或导入配置可从原版界面完成。

## 构建

构建需要 Python 3（含 `fonttools` 和 `brotli`）、Node.js（用于 `scripts/optimize-web.mjs` 静态预压缩与骨架屏注入）、Git、Flutter 3.50.1、Go 1.27 和 Linux 版 `fnpack`。在独立目录准备 FlClash-web v0.9.5 的前端源码，按其 `build.sh` 中的步骤固定 FlClash 及子模块版本、下载 SQLite Wasm 并运行 `scripts/prepare_web.py --apply`。随后在本项目根目录构建前端、执行静态资源优化并生成 FPK。Go 后端从固定提交构建并通过私有 Unix Socket 提供服务。

```sh
python3 upstream/prepare.py
python3 upstream/prepare_han_font.py /path/to/FlClash-web/FlClash/arb/intl_zh.arb .build/han-fonts
python3 upstream/prepare_wasm.py /path/to/FlClash-web/FlClash .build/web-wasm --han-fonts .build/han-fonts
node scripts/optimize-web.mjs --src .build/web-wasm --dst .build/web-wasm-opt
python3 backend/build.py --go go --output .build/flclash-web
(cd gateway && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o ../.build/flclash-gateway .)
sh build-fpk.sh "$(command -v fnpack)" .build/flclash-web .build/flclash-gateway .build/web-wasm-opt upstream/cache/licenses
```

构建产物与 SHA-256 校验文件写入 `dist/`。套件图标沿用 [FlClash-web 底图](https://github.com/libzonda/FlClash-web/blob/v0.9.5/overlay/web/icons/Icon-512.png)，右下角使用 `art/fnos-badge.svg`。需要重新生成图标时，可在 fork 中执行 `npm install --prefix fnos/art --no-save --package-lock=false sharp@0.34.5` 和 `node fnos/art/generate-icons.cjs`。

## 安装与运行

下载 [最新 FPK 与 SHA-256 校验文件](https://github.com/Sheopeard/FlClash-fnos/releases/latest)。本地安装包未经飞牛应用中心签名，安装时按系统提示确认。已有版本可直接覆盖升级。

- 应用中心手动安装 `.fpk`，启动后在飞牛桌面打开 **FlClash**。
- 配置和数据库在 `${TRIM_PKGVAR}/data`。进程日志在 `${TRIM_PKGVAR}/run`。
- 普通 HTTP/SOCKS5 代理遵循 FlClash 配置。首版采用普通应用权限，TUN 需要单独的系统网络权限适配与实机验收。
- Flutter 渲染器、简体中文界面字形和地理规则数据随包提供。其他缺少的字形仍由 Flutter 按上游机制加载。

上游源码与许可证见 [FlClash](https://github.com/concord-net/FlClash/tree/v0.9.5)、[FlClash-web](https://github.com/libzonda/FlClash-web/tree/v0.9.5) 与 [Clash.Meta](https://github.com/concord-net/Clash.Meta)。
