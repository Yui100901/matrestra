# Matrestra

Matrestra 是单机 Go 与 SQLite 服务，配套按模块裁剪的管理端。支持按资源范围授权、托管凭据、登记节点和独立验证设备身份。授权中心可独立安装，提供产品发布、激活、心跳席位、续期和换机。执行图仍使用合成样板。交付顺序见 [规划总览 #1](https://github.com/Yui100901/matrestra/issues/1)。

- [独立授权中心安装与验收](docs/license-center.md)
- [P1 验收结果和未测范围](docs/p1-verification.md)
- [P2 验收结果和未测范围](docs/p2-verification.md)
- [来源核查与迁移去向](docs/sources/README.md)
- [工程决定与新旧差异](docs/decisions.md)
- [合成样例与分阶段验收](docs/acceptance.md)
- [构建、运行与开发约束](docs/host.md)
- [存储、升级和隔离恢复](docs/storage.md)
- [事务、作业与离线对账](docs/work.md)
- [安装包与模块边界](docs/modules.md)
- [控制台构建和浏览器验证](docs/web.md)
- [首位管理员与会话管理](docs/identity.md)
- [角色、范围、委派与独立审批](docs/roles.md)
- [凭据、用途与轮换](docs/vault.md)
- [资源目录、节点类型、分组与快照](docs/resources.md)
- [独立设备接入与临时客户端](docs/devices.md)
- [设备 HTTPS 入口、错误表与互通向量](docs/device-v1.md)
- [产品版本、功能与安装](docs/products.md)
- [商业许可、续期和换机](docs/licenses.md)
- [最小 Go 客户端与真实断网复跑](examples/license-client/README.md)
