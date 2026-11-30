# DNF 85 清风-1031 运维技能手册

> 目标：把本实例已经验证过的操作、数据位置和踩坑结论固化下来，避免重复试错。
>
> 配套文档：
> - `AGENTS.md`：项目路径、约束、协作规则
> - `plan.md`：待办、进度、变更摘要
> - `docs/开发日志.md`：按时间记录每次改动、证据、回滚点

## 1. 环境与安全边界

| 项目 | 位置 |
|---|---|
| 运行容器 | `dnf`（`restart always`） |
| 服务端数据 | 宿主 `/home/fy/ws/dnf-server/data` → 容器 `/data` |
| PVF | `/home/fy/ws/dnf-server/data/Script.pvf`（容器 `/home/neople/game/Script.pvf` 为软链） |
| 服务端二进制 | `/home/fy/ws/dnf-server/data/df_game_r`（32 位、未 strip、带符号） |
| frida 注入 | `/data/frida.js`（容器内路径），gadget 配置 `on_change: reload` |
| GM 网页 | `/home/fy/ws/dnf-gm`，systemd 服务 `dnf-gm`，端口 8080 |
| 部署凭据 | `/home/fy/ws/dnf-server/部署信息.txt`；不要把密码/密钥写进文档或提交 |

基本命令：

```bash
sudo docker ps --format '{{.Names}} {{.Status}}'
sudo docker logs --tail 100 dnf
sudo docker restart dnf
sudo docker exec dnf sh -c 'tail -20 /data/log/game_siroco11/current'
sudo docker exec dnf sh -c 'tail -20 /data/log/game_siroco52/current'
```

安全规则：

- 3306、8080、SSH 不直接暴露公网；远程优先 ZeroTier/SSH 隧道。
- 批量发物品、改等级、群发邮件前先确认。
- 所有生产配置改动先备份，再改，再验证，最后写日志。

## 2. 先分清：哪些改动在服务端生效，哪些必须改客户端

这是本项目最容易重复踩的坑。DNF 不是所有数据都由服务端权威计算。

| 功能 | 实际生效方 | 结论 |
|---|---|---|
| 怪物实际 HP / 死亡判定 | **客户端本地 PVF 为主** | 只改服务端 HP 表，怪物在客户端仍然按旧血量死亡，表现为“没生效” |
| 怪物经验、通关经验 | 服务端 | 改服务端 `serverparameter.etc`；客户端无需同步 |
| 普通掉落 | 服务端 | 改服务端掉落表 / 全局 `SetItemDropRate`；客户端无需同步 |
| 点券/代币/邮件 | 服务端 + MySQL | 走 billing 存储过程，客户端无关 |
| 任务完成 | 服务端 frida | 走 `clear_doing_questEx`，客户端只接收刷新 |
| 50/60/70级直升券 | 服务端 frida + PVF | 道具 7912/8331/8267 使用后升到 50/60/70；按职业标记目标等级以下主线 + 常规普通任务（普通任务不计 QP，排除转职/活动/副职业），只对未完成任务补发 QP；job4: 367个/QP1410、522个/QP2106、691个/QP2930 |
| 地图/怪物显示、HP 表 UI | 客户端 PVF | 客户端文件版本必须与服务端数据匹配 |

判断方法：

1. 先确认服务端内存里确实加载了新值（见第 4、5、6 节）。
2. 如果服务端值正确但游戏内无变化，优先怀疑客户端权威或客户端本地表。
3. 用 frida 在服务端打日志确认函数入参/出参，不要只看静态文件或 UI 血条。

### 2.1 怪物 HP/死亡为什么是客户端权威

服务端 `CParty::kill_monster` 收到客户端上报的怪物死亡时，会用客户端上报的伤害与 `ActiveStaticInfo::getHpMax()` 做比较；不一致时主要增加 hack 计数，并不会阻止死亡。实际怪物何时死亡由客户端本地数据决定。

推论：

- 修改 `monster/monsterapcdifficultybonus.tbl` 只改服务端的静态信息（经验和校验用），不会让客户端怪物变硬。
- 要让 HP 真正生效，必须让客户端也使用同一张 HP 表（替换客户端 `Script.pvf`，或对它做同样修补）。
- 所有一起玩的玩家都要换客户端文件；否则每个人看到的怪物血量不同。

## 3. PVF 修改标准流程

### 3.1 备份与工具

```bash
cd /home/fy/ws/dnf-server/data
cp -a Script.pvf Script.pvf.bak-$(date +%Y%m%d)-stepN
```

解析库：`/tmp/pvfpy/DNF_pvf_python-main/dnfpkgtool/pvfReader.py`
项目内副本：`/home/fy/ws/dnf-gm/pvf_reader.py`
Python 环境：使用 `/home/fy/ws/dnf-gm/venv/bin/python`（系统 Python 缺 `zhconv`，直接运行会报 `ModuleNotFoundError`）。

### 3.2 必须遵守的 CRC / 加密规则

- 文件内容改动后，该文件 CRC 必须重算：
  `new_crc = zlib.crc32(plaintext, leaf['fn']) & 0xffffffff`
- 用新 CRC 重新加密该文件；文件长度必须保持不变（原位修补）。
- 文件树 CRC 必须重算：
  `tree_crc = zlib.crc32(tree, numFilesInDirTree) & 0xffffffff`
- 用 tree CRC 重加密树，并写回 header 偏移 **48** 的 CRC 字段。
- 加密算法：整段字节流 rotate-right 26，再与 `crc ^ 0x81A79011` 按 32 位字异或；参考 `/tmp/patch_drops*.py`、`/tmp/patch_hp_exp.py` 或 `docs/开发日志.md`。

只改内容、不更新 CRC 的后果：服务端启动时在 `Loading Items` 阶段崩溃/退出。PVF 改完必须：

```bash
sudo docker restart dnf
```

### 3.3 数值表/配置的读取方式

- 很多 `.tbl` 的值是 **type 4 float**，不是整数；写入前先检查原始 unit 类型和值。
- 带键的配置（如 `serverparameter.etc`）先定位字符串 unit，再读取后面的连续 float unit。
- 验证时不要只 `read_File_In_List2` 打印解析值，还要重新加载 PVF 校验树 CRC/header，并抽查未修改文件内容长度/内容是否一致。

### 3.4 PVF 修改后的验证清单

- [ ] 新文件大小与原文件一致
- [ ] header CRC @48 == `crc32(tree, numFiles)`
- [ ] 目标值重新解析正确
- [ ] 未修改文件抽样一致
- [ ] 容器启动成功，频道 11/52 日志出现 `server has been started successfully`
- [ ] 运行时内存中的目标值确实为新值
- [ ] 记录备份文件名和回滚方法

## 4. 怪物 HP 表与运行时定位

### 4.1 三张表

| 文件 | 作用 |
|---|---|
| `monster/monsterapcdifficultybonus.tbl` | 全局默认 |
| `dungeon/towers/table/monsterapcdifficultybonus.tbl` | 塔类副本 |
| `dungeon/shonantournament/table/monsterapcdifficultybonus.tbl` | 四国竞技场 |

三张表结构一致，血量行是第 5 行（0 基数组下标 20–24，float）：

```text
[普通, 冒险, 勇士, 王者, 英雄]
原值: [1.0, 2.0, 2.5, 5.0, 5.0]
5×:   [5.0, 10.0, 12.5, 25.0, 25.0]
当前 10×: [10.0, 20.0, 25.0, 50.0, 50.0]
历史 50×: [50.0, 100.0, 125.0, 250.0, 250.0]
```

客户端必须同步同一张表的同一行；否则服务端值再高也不会影响客户端实际战斗。当前客户端文件为 `Client_Script_20261124_npcabyss.pvf`（guard 会自动下载最新版）。

### 4.2 运行时验证

- `DIFFICULTY_OF_DUNGEON_BONUS` 数据位于 `df_game_r` 的 `0x093f4a00`（当前镜像版本）。
- 血量行在 `+20..+24`（float）：运行时直接读进程内存可确认是否为 10/20/25/50/50。
- `ActiveStaticInfo`：
  - `+0x4`：HP 基数（int）
  - `+0x8`：HP 倍率（float，通常 1.0）
  - `getHpMax()` = `+0x4 × +0x8`
- `upgradeAbilityByDifficultyOfDungeon` 会按难度乘 HP 表，但只在服务端静态信息上生效；不能替代客户端表。

### 4.3 frida 实测 HP 的正确方式

临时 hook `0x088b813a`（4 参数版本），在 onEnter/onLeave 读取 `ActiveStaticInfo +0x4`、`+0x8`，记录难度、怪物等级、前后 HP。示例结论（悬空城，diff=2，等级 26）：

```text
基础 HP 3068 -> 加成后 38350   （历史 5× 档）
基础 HP 3068 -> 加成后 383500  （历史 50× 档）
基础 HP 3068 -> 加成后 76700   （当前 10× 档，diff=2 系数 25）
```

注意：

- 血条按百分比显示，始终是满的；不要用“血条看起来一样”判断。
- 等级/装备差距会让低倍率感知不明显；用击杀时间或实际 HP 日志判断。
- 诊断 hook 用完必须撤掉，避免长期占用/刷日志。

### 4.4 客户端 HP 文件分发

- 客户端 `Script.pvf` 必须备份后再替换。
- 可通过 GM 网页的静态目录临时提供文件，例如：
  `http://<服务端局域网IP>:8080/static/<文件名>.pvf`
- 下载地址只在临时测试期间开放，完成后撤掉链接；不要把客户端文件当公网资源长期暴露。

## 5. 经验（EXP）的正确字段

### 5.1 真实生效字段

反汇编 `CParty::getMonsterTotalExp` 确认：怪物击杀经验使用 `ServerParameterScript` 中的 **难度经验倍率数组**，对应配置文件 `etc/serverparameter.etc` 的：

```text
[dungeon difficulty exp bonusrate]
```

当前值（2026-11-24 经验提高到初始 15 倍后）：

```text
[15.0, 25.5, 30.0, 42.0, 33.45]
```

`[clear exp bonusrate]` 当前为 15.0，`[monster exp bonusrate]` 当前为 15.0；`[clear rank exp bonusrate]` 保持 `[0.1, 0.2, 0.24, 0.3, 0.4]`（初始的 2 倍）。

不是主要依赖：

```text
[monster exp bonusrate]   // 已设 15.0，但不是击杀经验主路径
[clear exp bonusrate]     // 通关经验 15.0
```

### 5.2 运行时结构

- `G_CDataManager()` 返回的 `CDataManager*` 存放在 `0x093fa7b0`。
- `ServerParameterScript` 在 `CDataManager + 0x68`。
- 字段：
  - `+0x360`：clear exp bonusrate
  - `+0x364`：monster exp bonusrate
  - `+0x398 + difficulty*4`：difficulty exp bonusrate（5 个 float）
  - `+0x3cc + difficulty*4`：difficulty drop bonusrate（5 个 float）

修改后必须重启并读运行时值验证，不能只看文件。

### 5.3 客户端经验

经验奖励一般由服务端下发；如果服务端运行时值正确、客户端经验仍完全不变，再检查客户端是否也在本地计算/显示经验表，并同步客户端 PVF。

注意：虽然经验是服务端权威，但当前登录受 PVF guard 哈希校验；只要服务端 `Script.pvf` 改了，就必须执行 `pvf-guard/sync_client_pvf.sh` 更新客户端副本/哈希，否则客户端无法登录。经验字段本身不需要客户端 PVF 参与计算。

## 6. 掉落（Drop）的正确倍率

### 6.1 主开关

普通掉落的主倍率是 `CDataManager::SetItemDropRate(float)`（`df_game_r` 地址 `0x083607d8`，当前版本）：

- 设置 `CDataManager + 0xb3f0` 的 `dropRate`。
- 同步调整 `CItemGeneratorMgr` 的掉落比例和 `sItemGenRef` 数据。
- 运行时字段：`dropRate` 读 `CDataManager + 0xb3f0`。

当前策略：服务端启动后由 frida 调用一次 `SetItemDropRate(10.0)`，两个频道的运行时 `dropRate` 都应为 10。

### 6.2 `[dungeon difficulty drop bonusrate]` 不是主开关

该字段（`ServerParameterScript + 0x3cc`）不应单独当作普通掉落总倍率使用：

- 当前恢复为相对值 `[1.0, 1.2, 1.4, 1.6, 1.8]`。
- 总掉落倍率由全局 `dropRate=10` 控制，避免同时改两处导致 100× 叠加。
- 如果以后要按难度再细分，先确认实际调用路径，再做乘积设计。

### 6.3 概率上限与感知

- 掉率最终会被 100% 上限截断；原本概率高的物品会表现为“必掉”，再提高倍率不会更明显。
- 判断掉落是否生效，应看低概率物品（粉装、硬币、特殊罐子等）或统计大量击杀，而不是只看白装数量。

### 6.4 frida 设置全局掉率的写法

```javascript
var G_CDataManager = new NativeFunction(ptr(0x080cc19b), 'pointer', [], {abi:'sysv'});
var SetItemDropRate = new NativeFunction(ptr(0x083607d8), 'void', ['pointer','float'], {abi:'sysv'});
SetItemDropRate(G_CDataManager(), 10.0);
```

注意：

- 地址只对当前二进制版本有效；换镜像必须重新核对符号/地址。
- 该设置是运行时内存修改，服务端重启后由 frida 的 `start()` 重新应用。
- 不要反复乘 10；函数内部会判断当前值是否已等于目标值。

## 7. frida 使用规则

- 文件：`/home/fy/ws/dnf-server/data/frida.js`
- gadget 配置：`/home/neople/game/frida.config`，`on_change: reload`，修改后会自动热加载，不必每次重启。（重启仍然是最稳妥的回退方式。）
- 日志：`/home/neople/game/frida_log/frida_<channel>_<date>.log`（由脚本内 `log()` 写入）。
- 修改前备份：`frida.js.bak-<日期>-<原因>`。
- 临时诊断 hook 完成后必须恢复备份并确认日志不再产生调试行。

已知坑：

| 现象 | 处理 |
|---|---|
| `setTimeout` / `api_scheduleOnMainThread_delay` 不触发 | 改用 `setInterval` + TimerDispatcher 节流 |
| `api_MySQL_exec` 返回 0 判断失败 | 该函数 **1 表示成功**，0 才是失败 |
| 热加载后旧 hook 还在 | 用 frida 端 `Interceptor.detachAll()` 或恢复脚本后重启确认 |
| 修改后频道 52 SIGABRT | 启动瞬时崩溃会自动重启；确认最终 `successfully started` 即可，持续崩溃则回滚 |

其他常用能力：

- `api_force_clear_quest` / `clear_doing_questEx`：任务完成
- `api_find_user_by_charac_no`：按角色号找在线用户
- `api_recharge_cash_cera`：点券
- GM 任务队列：`frida.gm_quest_queue`，每 2 秒轮询，单批 30 个

## 8. 计费 / GM 网页要点

- billing 库以 **UID 字符串** 为账号键，不是账号名。
- 点券：先 `usp_recharge` 写流水拿 `tran_id`，再更新 `cash_cera` 的余额和 `mod_tran`。
- 代币：用 `usp_point_process(..., 'A', ...)`；`usp_cera_point` 在当前库是坏过程，不要用。
- 物品/邮件：物品 ID 必须来自当前 PVF 索引（`items.json`）；同名材料与装备不要混用。
- GM 网页密码/数据库密码只在部署文件和 `AGENTS.md` 中，不要写进新文档。

## 9. 组网与客户端连接

- 对外主入口：ZeroTier `<虚拟IP>:5505`；Tailscale 备用。
- Windows 与服务器在同一 NAT 下时，ZeroTier 可能出现 hairpin/relay；优先用局域网 IP 或路由器回环，避免让玩家改 Windows 路由。
- GM 网页监听 `0.0.0.0:8080`；只给可信队友访问，长期应收敛到 SSH 隧道。

## 10. 客户端 PVF 校验 / 登录拦截（2026-11-24 上线）

### 10.1 链路

```text
玩家客户端
  dnf-pvf-guard.exe（计算 Script.pvf SHA-256，本地代理 127.0.0.1:15505）
      -> 服务端 5505（dnf-pvf-guard 校验代理）
          -> 容器内 gate 127.0.0.1:5506
```

- 外部只暴露 5505 校验代理；容器 gate 只映射到宿主机 `127.0.0.1:5506`。
- 客户端 guard 给登录请求加：
  - `X-DNF-PVF-HASH`：客户端 `Script.pvf` 的 SHA-256
  - `X-DNF-PVF-TS`：Unix 时间戳
  - `X-DNF-PVF-SIG`：HMAC-SHA256(secret, hash + "|" + ts)
- 服务端校验哈希、±300 秒时间窗、HMAC；失败直接 403，不转发 gate。
- 旧客户端直接访问 5505 没有签名头，会被拒绝；旧 PVF 哈希不匹配也会被拒绝。
- guard 启动时会先请求 `/pvf/manifest.json`；本地 PVF 哈希不一致时自动从 `/pvf/Script.pvf` 下载、校验、备份并替换，然后才启动登录器。

### 10.2 服务端文件/服务

| 项目 | 位置 |
|---|---|
| 服务端代理 | `/home/fy/ws/dnf-server/pvf-guard/dnf-pvf-guard` |
| 期望哈希 | `/home/fy/ws/dnf-server/pvf-guard/expected_sha256` |
| 客户端下载副本 | `/home/fy/ws/dnf-server/pvf-guard/client/Script.pvf`（由 5505 提供 `/pvf/Script.pvf`） |
| 同步脚本 | `/home/fy/ws/dnf-server/pvf-guard/sync_client_pvf.sh`（复制当前服务端 PVF + 更新哈希 + 重启 guard） |
| HMAC 密钥 | `/home/fy/ws/dnf-server/pvf-guard/hmac_secret`（不要写入文档/提交） |
| systemd | `dnf-pvf-guard.service`，监听 `0.0.0.0:5505`，上游 `http://127.0.0.1:5506` |
| 客户端 guard | GM 静态目录 `dnf-pvf-guard.exe` |
| 源码 / 构建 | 仓库 [`guard/`](../guard/)（`server/`、`client/`、`build.sh`、systemd unit；`hmac_secret` 不提交） |

常用命令：

```bash
sudo systemctl status dnf-pvf-guard
sudo systemctl restart dnf-pvf-guard
ss -lntp | grep -E ':(5505|5506)\b'
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:5505/healthz
```

### 10.3 更新 PVF 时的同步流程

1. 服务端 PVF 改完并重启。
2. 执行同步脚本：
   ```bash
   /home/fy/ws/dnf-server/pvf-guard/sync_client_pvf.sh
   ```
   脚本会复制当前服务端 PVF 到 `pvf-guard/client/Script.pvf`、更新 `expected_sha256`、重启 `dnf-pvf-guard`。
3. 玩家下次运行 guard 时，guard 读取 `/pvf/manifest.json`，发现本地哈希不同，自动下载 `/pvf/Script.pvf`、校验 SHA-256、备份旧文件并替换，然后启动登录器。
4. 旧 guard（没有自动更新逻辑）或旧 PVF 仍会被 403；需要给玩家发新 guard。

### 10.4 客户端使用

- 把 `dnf-pvf-guard.exe` 放在 `dnf-launcher.exe`、`Script.pvf` 同一目录。
- 正常运行 `dnf-pvf-guard.exe`：
  1. 读取 `Config.toml`/备份里的服务器地址；
  2. 请求 `/pvf/manifest.json`，必要时自动下载并替换 `Script.pvf`（旧文件备份为 `Script.pvf.bak-pvfguard`）；
  3. 启动本地代理 `127.0.0.1:15505`，重写 `Config.toml` 的 `server_url`，启动 `dnf-launcher.exe`。
- 首次更新会下载约 176MB，控制台窗口要保留；更新完成后登录。
- `Config.toml.bak-pvfguard` 保存原始服务器地址；guard 再次启动会从备份读取上游地址。
- 不要直接启动旧 `dnf-launcher.exe`：它不会带签名头，会被 5505 拒绝。
- 如果更新失败，guard 会退出并保留旧文件；检查 5505 是否可访问、磁盘空间是否足够。

### 10.5 安全边界

- 服务端校验的是客户端上报并签名的哈希，不是直接读取客户端文件；有能力的用户可以伪造客户端/代理，不能把它当成强反作弊。
- 对朋友/普通误用旧客户端的场景足够；如需更强防护，需要登录器内嵌签名/反调试/服务端行为校验。

## 11. 修改前检查表（必做）

- [ ] 确认是服务端生效还是客户端权威（见第 2 节）
- [ ] 备份 PVF 和/或 frida.js，并记录备份名
- [ ] 只改目标文件内容，保持文件长度不变
- [ ] 重算文件 CRC、加密树、header CRC
- [ ] 重新解析验证目标值
- [ ] 重启后确认频道 11/52 ready
- [ ] 读运行时内存确认值生效
- [ ] 在 `plan.md` 和 `docs/开发日志.md` 记录：改了什么、证据、回滚文件、待验证项

## 12. 回滚

- PVF：停止容器 → 用对应 `Script.pvf.bak-*` 覆盖 → 启动 → 验证频道。
- frida：覆盖对应 `frida.js.bak-*`，等待热加载或重启容器。
- 客户端：恢复客户端目录下备份的 `Script.pvf`，重启客户端。
- 回滚后同步更新 `plan.md` / 开发日志，不要把失败改动留在“已完成”里。
## 13. 把装备加入深渊随机掉落池（2026-11-24 实践）

### 13.1 真正决定是否进入随机池的字段

- `CItemGenRateTable::generateTable` 会遍历 `CItemList`（从 `equipment/equipment.lst` 加载的所有装备），过滤：
  - `CItem::get_gen_rate() == 0` → 跳过
  - 稀有度不匹配 → 跳过
  - 装备类型不匹配 → 跳过
  - `CItem::isSpecialMonsterDropItem()` 为真 → 跳过
- `get_gen_rate()` 读取 CItem +0x50，来源是装备 `.equ` 的 `[creation rate]`。
- 缺 `[creation rate]` 的装备，即使有物品 ID、能 GM 发放，也不会进入普通/深渊随机池。
- `[item category] boss drop` 会把装备标记为特殊怪物掉落，`generateTable` 直接跳过；要让它在深渊出，需删除该分类。
- `(r)baseItemDictionaryTable.etc` 是经验/等级相关映射，不是深渊直接物品池；不要只改它。

### 13.2 本次操作规则

- 给目标 `.equ` 增加：
  ```text
  [creation rate]
  500
  ```
  字符串索引 172，值为 int（type 2）。
- 对 `[item category] boss drop` 的三件装备删除整个分类段。
- 装备等级由 `.equ` 的 `[minimum level]` 提供；深渊按等级范围筛选，不需要手动把 ID 塞进每个等级段。
- 修改 `.equ` 会改变文件长度，必须完整重排 PVF 数据区，不能只原位改 CRC/偏移。

### 13.3 改长度后的 PVF 重排要点

1. 文件树里 `fileLength` 存的是**未补零的明文长度**；读取时按 4 字节向上取整。
2. 文件 CRC 必须对**补零后的完整明文**计算，并带 `fn`：
   `zlib.crc32(padded_plaintext, leaf['fn'])`。
3. 所有文件按原 `relativeOffset` 顺序重新拼接新数据区：
   - 未改文件复制原加密字节；
   - 改过文件重新加密；
   - 重算每个文件的新偏移，更新文件树的 `fileLength`、`crc`、`relativeOffset`。
4. 重新加密文件树、更新 header 偏移 48 的 CRC。
5. 验证：
   - 解析新 PVF 能读取所有 343,377 个文件；
   - 遍历每个文件，`zlib.crc32(decrypt(encrypted), fn)` 与树 CRC 全部一致；
   - 服务端日志出现 `Loading Items Success` 和频道 `started successfully`。

本次参考脚本：`/tmp/add_npc_abyss.py`（实际逻辑可复制到新脚本，文件不长）。

## 14. 50/60 级直升券（2026-11-25）

### 14.1 道具与使用路径

- 50 券：stackable `7912`；60 券：stackable `8331`（`stackable/event/atmage/event_8331.stk`）；70 券：stackable `8267`（`stackable/event/comeback/event_8267.stk`，原活动空壳道具改造）。
- 均为账号绑定、`[stack limit] 1`、`[etc] 1`、`[expUp] 100` 占位；真实升级由 frida 处理。70 券等级范围改为 1~84（原 8267 是 19~59）。
- frida 同时挂 `CUser::increase_status` 与 `CUser::use_stackable`，检测到 7912/8331/8267 后按角色号调度；只有角色在线才会执行。
- 升级走 `CUser::gain_exp_sp` 到目标等级；任务不走任务队列，直接用 `WongWork::CQuestClear::setClearedQuest` 标记。

### 14.2 任务数据

- 文件：`/data/quests_1_49_qp_job{N}.txt`、`/data/quests_1_59_qp_job{N}.txt`、`/data/quests_1_69_qp_job{N}.txt`，每行 `quest_id,qp`；生成脚本 `data/gen_quests_1_69.py`（可传目标等级参数）。
- 内容 = epic 主线 + 常规 `[common unique]` 普通任务；普通任务通常没有 `[quest point]`，所以只标记、不加 QP。
- **排除** `n_quest/job/`（转职）、`n_quest/Event/`、`n_quest/twdf/`（活动/教程）、`n_quest/Expertjob/`（副职业），避免误标关键任务。
- 只对 `clear_quest` 中尚未完成的任务累计并补 QP；已完成的 `skipped`。
- job4（free）当前数量：50 券 367（284 主线 + 83 普通）/QP1410；60 券 522（417 主线 + 105 普通）/QP2106；70 券 691 个/QP2930（等级下限 ≤69，其中 60~69 新增 183 个/QP882）。

### 14.5 材料倍率（2026-11-26 改为 1~20 倍）

- `Inven_Item::set_add_info`（0x080CB884）的 `args[1]` 就是**数量本身**，不是倍率；想按倍数放大必须先读原值再写回 `原值 × N`。
- 当前实现：`old = args[1]`，`mult = get_random_int(1, 21)`，`new = min(old * mult, 堆叠上限)`。
- 只在这三种场景生效，其它写入原样放行：
  - 击杀掉落：`CParty::kill_monster`（0x085A27E8）进出设置 `drop_enhance_in_kill`
  - 世界掉落：`WongWork::CWorldDrop::generateRandomItem`（0x085383B8）设置 `drop_enhance_in_world_drop`
  - 任务击杀材料收集：`CUser::CheckQuestMonster`（0x0866CB04）设置 `drop_enhance_in_quest`（只加收集计数，不进背包）
- 场景标志必须是 **onEnter 置真 / onLeave 置假**；用 `onLeave` 里读 `args` 无效（frida 的 args 只在 onEnter 可用）。
- 验证方式：日志 `material x12 (kill) item=3205 1 -> 12`，括号里标明场景。

### 14.4 分解 / 材料数量 / 直升券的三个坑（2026-11-26 实测修复）

- **分解师 ×10 已在 2026-11-27 取消**：因为与全局倍率收益冲突，当前不再钩 `DisJoint::GetResult`；仅保留炼金/人偶/附魔 `get_extraction_count` ×10。
- **分解师 ×10 要钩 `DisJoint::GetResult`（0x084733F6），不是 `get_disjoint_result_`（0x085D234A）**。
  实际分解链路是 `DisPatcher_DisJointItem::_disjoint` → `DisJoint::GetResult(全局结果表)` 现算数量 → `set_add_info` → 生成物品；`get_disjoint_result_` 只给预览用，钩它只改界面不落库。
  如需恢复分解额外 ×10，必须重新加回 `DisJoint::GetResult` 钩子，并确认不会与全局倍率叠乘。
- **`Inven_Item::set_add_info`（0x080CB884）是全局写入点**，分解、商店、任务、合成、掉落都会经过。
  材料 10~100 的钩子必须限定作用域，否则会把分解产出一次性改成随机 10~100（表现为“分解 ×10 时有时无、重登回默认”）。
  现用两个标志：击杀中 `drop_enhance_in_kill`（`CParty::kill_monster`）与世界掉落 `drop_enhance_in_world_drop`（`WongWork::CWorldDrop::generateRandomItem` 0x085383B8），两者都不成立时直接放行原值。
- **直升券钩子的第二个参数是槽位不是物品 ID**：`CUser::increase_status(short itemIndex)`（0x086657FC）与
  `CUser::use_stackable(short slot, ...)`（0x0865E0AE）传的都是背包槽位；必须用槽位读出 `Inven_Item` 再取 itemKey，
  否则券检测不到、也不会被扣除（表现为“使用后券还在”）。
- **70 券走的是 `increase_status`，原函数不会消耗物品**。必须在 `onLeave` 同步执行升级/任务/槽位，再主动
  `CInventory_delete_item(inven, 1, slot, 1, 8, 1)`；`use_stackable` 路径原函数已消耗，不能再删一次（否则删到别的格子）。
  旧实现用延迟 apply，客户端等不到结果会掉线。
- 同一地址只能挂一个 `Interceptor.attach`，重复挂会静默覆盖前一个 hook；新增钩子前先 grep 地址是否已被使用。

### 14.3 注意事项

- **不要新增道具 ID**：`stringtable.bin` 的条目数 `n` 后面紧跟的数据区里，`[name]/[name2]/[explain]` 等键和路径串共用同一批 offset 条目，尾部还有 PVF 生成器写入的 `stackable.kor.str` 等元数据；直接追加字符串会让所有 `.lst` 解析错位（表现为 `struct.error`/列表加载失败）。新增道具需要重建整张 stringtable，风险高。
- 改已有道具（如 8267）时，名称在 `stackable/stackable.kor.str` 的 `name_{id}>…` 行；改 str 后文件长度变化，必须重排数据区并重算所有 `relativeOffset`。
- 更新 PVF 后必须重启容器（加载新道具），并执行 `pvf-guard/sync_client_pvf.sh`，否则客户端无法通过 PVF 哈希校验。
- 重启会清掉重复 hook；只热加载时旧 hook 可能残留。
- 直接标记只改完成标记，不会领取任务物品/经验/金币，也不会自动转职或改变副职业。
- `charac_quest_shop.qp` 可能在重登/存档时按已完成任务重算；手动调 QP 不保证持久，需先确认期望口径。
- 批量标记会刷新任务列表并可能产生大量完成提示，建议先小范围/单角色验证。

## 15. 商店卖价 / 装备价值（85 服，2026-11-25）

### 15.1 计算公式

服务端 `Store::GetSellItemPrice` → `getItemSellPrice`：

```text
sell = floor([value] × percent / 1000)
装备再乘：当前耐久 / 最大耐久
可堆叠物再乘数量
```

- 基数 `[value]`，不是 `[price]`；`[price]` 是商店购买价，`[repair price]` 是修理价。
- `percent` 来自 `equipment/pricetable.tbl` 的 `[percent]`。
- 当前值：`[200, 150, 1000]`。
  - 普通装备：`[0] = 200` → 20%
  - 随机属性装备：`CEquipItem::IsRandomOption()` 为真，使用 `[2] = 1000` → 100%
- 随机属性装备通常指带随机属性/魔法封印的装备，不是按稀有度区分。

### 15.2 本次批量改值

- 所有有 `[value]` 的装备模板 ×10；共 27,225 个文件、28,232 个字段。
- 未修改 `[price]`、`[repair price]`。
- 新 PVF SHA-256 `2411523e...`，全量 CRC/header/tree 通过。
- 普通装备最终卖价约 ×10；随机属性装备约 ×333（100% / 3% × 10）。
- 参考脚本：`/tmp/patch_value10.py`；旧 PVF 备份 `Script.pvf.bak-20261125-before-value10-live`。

### 15.3 注意事项

- 卖价按当前耐久比例；低耐久装备先修理再卖更划算。
- `getItemSellPrice` 也被分解/分解机等逻辑调用，改全局 `[value]`/`[percent]` 可能同步影响这些收益。
- 改 PVF 后必须重启频道并同步 guard；客户端显示的卖价依赖同一 PVF。

## 16. Boss 额外池 / 深渊史诗 / 槽位与难度（2026-11-27）

### 16.1 `checkBossRoom` 不可靠 / boss 模板 ID 取参

- `CParty::checkBossRoom()`（0x0822D8F6）不是“是否 boss 房”，而是
  `CBattle_Field::check_end_point()`（0x0822CFA6）：比较当前坐标与地图终点坐标。
- 远古 / 魂·远古 / 异界的 boss 房经常不是地图终点，因此用它当额外池门槛会整池跳过。
- **`CParty::kill_monster` 的 `args[2]` 是地图 UID，不是怪物模板 ID**。按它匹配 boss 白名单会全部不中。
- 正确做法：钩 `CBattle_Field::kill_monster`，在 `onLeave` 读 `map_monster+0xc`（`int`）才是怪物模板 ID；
  `CParty::kill_monster` 里只保存 party / killer / UID，等 `CBattle_Field` 触发时再匹配。
- boss ID 不要手抄：读 `.dgn` 的 `[boss map]`，再用 `.map` 的 `[dungeon]` 字段反查同 dungeon id 的 boss 图，
  取 `[monster]` 行里带 `[boss]` 的 ID。本次据此修正：
  - 魂·悲鸣 `61756`（不是 61757）
  - 魂·卡勒特 `61136`
  - 异界哥布林王国 `61809`、兰蒂卢斯鹰犬 `61416`
- 三档领主额外池：
  - 券池 `TICKET_BOSS_DROPS` **6 件逐件独立**：70 券 `8267`、+12/+13 增幅 `8237/8324`、+12/+13 强化 `8380/7814`、强化保护券 `8378`；
  - 主额外池 `TICKET_BOSS_EXTRA_DROPS`（TP+1 `1204`、SP+20 `1038`、硬币 `8388×100`、增幅书 `1286`、分解机 `2600548×20`）逐件独立；
  - 独立池：毕业附魔宝珠 26 件、顶级灿烂徽章 16 件，各池一次判定；命中后用 `pick_random_unique(pool, 3)` 取 3 件不重复物品，分别掉落、每件 1 个；三国礼盒已删除，不再掉落；
  - 异界 Boss 专属礼盒池：2期防具 `8382`、3期防具 `8383`、2期辅助/魔法石 `8670/8671`，命中后随机 1 种，概率沿用 `rd.rate`（异界 15%~22.5%）；
  - 魂图 Boss 惊喜掉落：`镇魂之石 10000204 ×10`，概率沿用 `rd.rate`（魂图 20%~27.5%）；7 个魂图 Boss 全清期望约 14~19 个，约 10 倍毕业速度；
  - 基础（远古）难度 1~5 为 10%/12.5%/15%/17.5%/17.5%（千分比数组 `[0,100,125,150,175,175]`），异界 +50（+5 个百分点），魂图 +100（+10 个百分点）；
  - 难度用 `CBattle_Field::get_dungeon_diff`（0x080F981C）从 `party+0xB24` 读取；副本索引用 `CBattle_Field::get_dungeon_index`（0x0822D0D8）从同一对象读取；
  - 时空之门普通副本 `TIME_GATE_DUNGEON_IDS`（70~77/515/518/10001/10002）直接跳过 Boss 额外池；`61614/61628` 是 TimeGate/OldScreamingCave 怪物，已从 `ANCIENT_BOSS_IDS` 移除；
  - 数量 >1 的条目由 `CBattle_Field::drop_item` 钩子改写 `map_item+0x17`，生成地面堆叠，不进背包；目前只有硬币 100、分解机 20；宝珠/徽章改为随机 3 件逐件掉落，不走堆叠；
  - 异界材料 `OTHERVERSE_MATERIAL_IDS`（`3311/3290/3293/3245/8041/4327/1183/1254-1257/4342/4485/3228/3229/3302/4735-4738/3287-3289`）在 `CBattle_Field::drop_item` 地面掉落钩子固定 ×10；`set_add_info` 对它们跳过，避免与随机 1~20 叠加；
  - 分解异界装备：`otherverse_equipment_ids.txt`（7,710 件）白名单；钩 `DisJoint::GetResult`（0x084733F6）和 `CDisjointer::get_disjoint_result_`（0x085D234A），把 `DisJointResult` 的 main/extra/big ×10；
  - `map_item+0x12` 是 **32 位 item id**（`put_int`），不能 `& 0xffff`；`map_item+0x17` 是 stackable 的 count（`Inven_Item.add_info`，4 字节），直接 `readInt/writeInt`；
  - 落点分散：`CParty::drop_item_gm` 的固定通知坐标 300/240 在 `0x85A75A1` 处写入栈，钩子只在 `drop_enhance_scatter` 为真时随机偏移 ±80 后写回 `[ebp-0x20]/[ebp-0x1e]`；
  - 约定：以后新增额外池物品默认独立爆率（`TICKET_BOSS_EXTRA_DROPS`），不再使用共享随机池。
- 泰拉石：`TERRA_WEAPON_BOSS_IDS = { 17: 1 }`，只有牛头械王掉；它和虫王 `61143` 只走专属池，不参与通用额外池。不要再用 `ANCIENT_MONSTER_IDS` 泛匹配。

### 16.2 深渊史诗概率

- 文件：`etc/itemdropinfo_monster_hell.etc` 的 `[basis of rarity dicision]`。
- 每组 6 个 int：`0, rarity1上界, rarity2上界, rarity3上界, rarity4上界, 1000000/1000002`。
  `CMonsterDrop_Hell::generateSpecificItem` 生成 1~1,000,000 随机数，`CLuckPoint::GetItemRarity` 按累进阈值返回 rarity；
  `chooseItem` 再按 rarity 选物品。
- rarity 3 = 神器，rarity 4 = 史诗。要“史诗 ×10”就移动 rarity4 的下界，同时移动 rarity3 下界保持神器区间宽度，避免阈值乱序。
- 本次：第一组 `965000→650000`（3.5%→35%），第二组 `998500→985000`（0.15%→1.5%）。
- 第 2/3 件史诗：frida 钩 `CMonsterDrop_Hell::generateSpecificItem`（0x08535726），按 CParty 统计 60 秒窗口内已出史诗；已 1 件时 20% 补第 2 件，已 2 件时 20% 补第 3 件。补件用 `CItemGenRateTable::chooseItem(hell+0x254, 2, 4, refData[0x35])` 选当前等级池，再用 `drop_item_gm` 掉落。

### 16.3 辅助装备/魔法石槽位

- **正确字段是 `taiwan_cain.charac_stat.add_slot_flag`**（不是 `add_equipslot_flag`）；它对应 `_Charac_info+0x123E` 的字节：
  - bit0 = 辅助装备（任务奖励 `[slot expansion] 20`）
  - bit1 = 魔法石（`[slot expansion] 21`）
- `add_equipslot_flag` 是同一张表里的另一列（所有角色都为 1），与槽位开关无关，不要写错。
- 读/写：`CUserCharacInfo::GetCurExEquipSlotStat`（0x08696AFE）/ `SetCurExpEquipSlotStat`（0x084EC44C）。
- 70 券标记任务不会自动发任务奖励，所以必须额外置位；置位后可用
  `MSG_EXPAND_EQUIPSLOT_FLAG_UPDATE`（header type=1, id=0x18E，两个 byte：`1` + 新 flag）立即刷新客户端。
- **70 券 SP 异常**：`CUser::gain_exp_sp(int, int&, int&, eExpAddReason, int, bool)` 的后两个 `int&` 是
  `_check_level_up` 的 SP/SFP 累加输出。frida 调用前必须 `writeInt(0)` 清零；否则未初始化栈值会被当已有值累加，
  SP 变成 `0x01000000+`（如 `16777231`）。
- **70 券删除**：`CInventory::delete_item` 只删服务端对象，不发客户端刷新、不立即存库。删除成功后补：
  `CUser::SendUpdateItem(user, 1, 0, slot)`（0x0867C2D8）+ `CUser::SaveInventory(user)`（0x0864FE52），
  否则客户端继续显示，重登可能复活。
- 参考 `CUser::quest_reward` 中 reward type 0x16 的分支（0x0867087D 起）。

### 16.4 所有副本难度解锁

- 客户端难度选项来自 `CUser::SendDungeonClearList`（0x086781B4）发送的 `CDungeonClear`：
  `short dungeon + char difficulty`，header `(0,5)`。
- 服务端可用 `WongWork::CDungeonClear::addClearedDungeon(short, char)`（0x08374F24）直接写入；
  `CDungeonClear` 指针由 `CUserCharacInfo::getDungeonClearRefW`（0x084B42CC）取得（会自动 enable save）。
- 难度是 1~5（1 普通 … 5 英雄）；`CParty::checkDungeonDifficulty` 对 0 直接拒绝，可印证不是 0-based。
- 本次登录时把 `/data/dungeon_ids.txt`（从 `dungeon/dungeon.lst` 生成，333 个 ID）全部写 5，并同步 `member_dungeon`（格式 `id|diff,id|diff`）。

## 17. 商店价格与普通图粉装（2026-11-27）

### 17.1 商店价格

- NPC 的 `[role] [item shop] <id>` 指向 `itemshop/itemshop.lst` 的 `<id>` 行；赛丽亚是 `15` → `itemshop/equipmentshop7.shp`。
- `.shp` 的 `[sell item]` 是一个整数列表，列表以 `[/sell item]` 结束；新增商品必须插在 `[/sell item]` 之前，否则会被解析进 `[message]`。
- 购买价来自道具 `.stk` 的 `[price]`（`CItem::get_price()` 读 CItem+0xC），不是 `[value]`；`[value]` 是卖店价基数。
- `.stk` 增加 `[price]` 会改变文件长度，必须完整重排 PVF 数据区、重算所有 offset/CRC。

### 17.2 普通图粉装

- `[basis of rarity dicision]` 每行 6 个 int 是 rarity 0~5 的累进上界：
  - `232829 440000 700000 1000000 1000001 1000002`
  - 白 23.2829%、蓝 20.7171%、紫 26%、粉 30%、史诗 0.0001%。
- `itemdropinfo_monseter.etc` 与 `_extra.etc` 的 4 组行必须一起改；`itemdropinfo_object.etc` 是可破坏物，白/蓝基数不同但粉装同样 30%。
- 远古图普通怪物复用 `CMonsterDrop` 普通表，因此同步生效；远古 Boss 的 `etc/independent_drop.etc` 是独立掉落表，有自己的权重和难度概率，不遵循普通图稀有度表。
