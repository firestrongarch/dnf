# AGENTS.md — 本项目协作与运维说明

本目录是 **llnut/dnf（DNF 85 级 · 清风-1031 版）Docker 服务端** 的源码快照（无 .git 历史）。
实际运行的实例部署在本机，以下为 agent / 维护者必须了解的事实与约束。

## 文档索引

- `docs/skill.md`：PVF / frida / 客户端与服务端生效面的操作手册与踩坑清单。
- `docs/开发日志.md`：按时间记录改动、验证证据、根因与回滚点。
- `docs/与原仓库总体改动.md`：当前线上服相对原始仓库/原始备份的总体改动总览（需持续维护）。

## 运行架构与关键路径

| 组件 | 位置 / 说明 |
|---|---|
| 游戏容器 | `dnf`（镜像 `crpi-0ghho6wxim378ik8.cn-hangzhou.personal.cr.aliyuncs.com/llnut/dnf:debian13-qf1031-latest`，`restart always`） |
| 启动脚本 | `/home/fy/ws/dnf-server/start.sh`（含 seccomp、端口、卷、Tailscale 环境变量） |
| 容器资源 | `--cpus=4 --memory=6g --shm-size=3g`（2026-11-23 由 2/2g/2g 上调；自动调优档位为 micro） |
| 数据卷 | 宿主 `/home/fy/ws/dnf-server/data` → 容器 `/data`（PVF、run、dp、log、scheduler） |
| 部署档案 | `/home/fy/ws/dnf-server/部署信息.txt`（地址、密钥、密码、端口、备份路径） |
| GM 网页 | `/home/fy/ws/dnf-gm`（Flask + waitress，systemd 服务 `dnf-gm`，端口 8080）；含 ZeroTier 连接状态卡（`/api/zerotier`，只读调用 `sudo -n zerotier-cli`）和在线状态徽标（`frida.online_users` + `/api/online`） |
| 对外入口 | ZeroTier 虚拟 IP（地址与网络 ID 已脱敏），外部登录入口 `http://<虚拟IP>:5505` 为 **PVF guard**；容器内 gate 仅在宿主机 `127.0.0.1:5506` |
| MySQL | 宿主 `127.0.0.1:3306`（仅本机映射）；root/`<已脱敏>`；受限账号 `gm` |

常用命令：

```shell
sudo docker logs -f dnf                     # 容器日志
sudo docker restart dnf                     # 重启（PVF 改动后必须；frida 通常热加载）
sudo systemctl restart dnf-gm               # 重启 GM 网页
sudo systemctl status dnf-pvf-guard         # 客户端 PVF 校验代理（5505 -> 5506）
sudo docker exec dnf s6-svstat /run/service/game_siroco11   # 频道状态
```

## 必须遵守的经验规则（均已踩坑验证）

1. **PVF 修改**（`/home/fy/ws/dnf-server/data/Script.pvf`）
   - 修改前必须备份；文件长度不变的改动可原位修补。
   - 文件 CRC = `zlib.crc32(plaintext, leaf.fn)`（`fn` 为文件号）；**改内容必须重算 CRC**，并用新 CRC 重加密该文件。
   - 然后重加密文件树（`crc32(tree, numFiles)`）并更新 header 偏移 48 的 CRC 字段。
   - 加密算法：rotate-right 26 + XOR（key = crc ^ 0x81A79011），参考 `/tmp/patch_drops*.py`（或按 plan.md 重建）。
   - 改完必须 `docker restart dnf`。
   - 掉落/服务端经验等通常只需改服务端；**怪物 HP/死亡由客户端本地 PVF 决定**，改 HP 必须同步客户端 `Script.pvf`（见 `docs/skill.md` 第 2、4 节）。
   - 登录现在受 PVF guard 保护：客户端必须运行 `dnf-pvf-guard.exe`；外部 5505 只接受带 SHA-256/HMAC 签名的请求。PVF 更新后执行 `/home/fy/ws/dnf-server/pvf-guard/sync_client_pvf.sh`（同步 `pvf-guard/client/Script.pvf`、`expected_sha256` 并重启 guard）；客户端 guard 会自动下载新 PVF。
2. **点券 / 代币**
   - billing 库以 **UID 字符串** 为账号键（不是账号名）。
   - 点券必须走 `usp_recharge`（写流水拿 tran_id），再更新 `cash_cera` 的余额与 `mod_tran`。
   - 代币走 `usp_point_process(..., 'A', ...)`；`usp_cera_point` 在当前库是坏过程（引用不存在的表），不要用。
3. **DP / frida 插件**（`/home/fy/ws/dnf-server/data/frida.js`）
   - 与镜像版本强绑定，修改前备份；修改后通常热加载（gadget 配置 `on_change: reload`），异常时重启容器。
   - 已有能力：`api_force_clear_quest` / `clear_doing_questEx`（任务）、`api_recharge_cash_cera`（点券）、定时器框架、在线用户查找。
   - 50/60/70级直升券：stackable `7912`（50级）/`8331`（60级）/`8267`（70级，原活动空壳道具改造），使用钩子检测后走正常经验升级；按角色职业直接标记目标等级以下的主线 + 常规 `[common unique]` 普通任务（普通任务不计 QP），只对未完成任务补 QP；排除 `job/`、`Event/`、`twdf/`、`Expertjob/`。数据 `/data/quests_1_49_qp_job{N}.txt` / `quests_1_59_qp_job{N}.txt` / `quests_1_69_qp_job{N}.txt`；job4 分别为 367 个/QP1410、522 个/QP2106、691 个/QP2930。仅 GM 邮件发放，不再走 `gm_quest_queue`。70 券走 `increase_status`，原函数不消耗物品：在 `onLeave` 同步生效后主动删券；`use_stackable` 路径原函数已消耗，不重复删。`gain_exp_sp` 的 SP/SFP 输出参数必须先清零；删券后补 `CUser::SendUpdateItem` + `CUser::SaveInventory`，否则 SP 异常/客户端不消失。
   - GM 任务队列：`frida.gm_quest_queue`（由 GM 网页写入），frida 每 2 秒（setInterval + TimerDispatcher 节流）分批完成，单批 30 个；`api_MySQL_exec` 返回 **1 表示成功**（0 为失败）。
   - 商店卖价：`equipment/pricetable.tbl` 的 `[percent]` + 装备 `[value]`；普通 20%、随机属性 100%，装备再乘耐久比例。改 PVF 后同步 guard。
   - 掉落增强（2026-11-26）：frida 在 `CParty::kill_monster` 上下文按 `/data/material_ids.txt`（581 个 ID：571 个 `[material]` + 印章类）把击杀材料数量按原数量 × 随机 1~20（受堆叠上限约束），任务击杀材料收集（`CUser::CheckQuestMonster`）同样生效，**不判断角色等级**；远古 Boss 通过 `CParty::drop_item_gm` 额外掉装备。其他 Boss 暂用按职业泰拉石武器，虫王固定三首饰配置。
   - Boss 额外池（2026-11-27/28）：不再使用不可靠的 `checkBossRoom`（实为 check_end_point）；**`CParty::kill_monster` 的 `args[2]` 是地图 UID，不是怪物 ID**，必须钩 `CBattle_Field::kill_monster` 并在 `onLeave` 读 `map_monster+0xc`。基础（远古）难度 1~5 为 10/12.5/15/17.5/17.5%，异界 +5、魂图 +10 个百分点。券池 6 件逐件独立 + 主额外池（TP+1/SP+20/硬币×100/增幅书/分解机×20）逐件独立 + 两个独立池（附魔宝珠 26 件、灿烂徽章 16 件，命中后各随机 3 件不重复物品、分别掉落；三国礼盒已删除）。硬币/分解机等数量 >1 的物品由 `CBattle_Field::drop_item` 改写 `map_item+0x17` 生成地面堆叠，不进背包。`CParty::drop_item_gm` 的固定通知坐标 300/240 在 `0x85A75A1` 随机偏移 ±80，避免多件重叠。泰拉石只认牛头械王 `17`（它和虫王 `61143` 只走专属池，不参与通用额外池；狄瑞吉 `62116` 走瘟疫池 + 通用池）。异界 Boss 池额外掉 3 种勇者礼盒（`8382/8383/8670/8671`，随机 1 种，`rd.rate`）。魂图 Boss 惊喜掉落 `镇魂之石 10000204 ×10`（`rd.rate`，约 10 倍毕业速度）。异界材料（`3311/3290/3293/3245/8041/4327/1183` 等）固定 ×10；分解异界装备（`/data/otherverse_equipment_ids.txt`，7,710 件）结果 ×10。时空之门普通副本 `70~77/515/518/10001/10002` 通过 `get_dungeon_index` 跳过 Boss 额外池；`61614/61628` 是 TimeGate/OldScreamingCave 怪物，已从 `ANCIENT_BOSS_IDS` 移除。70 券槽位字段是 `charac_stat.add_slot_flag`（不是 `add_equipslot_flag`）；角色登录时 frida 把 333 个副本难度解锁到 5（`/data/dungeon_ids.txt`）。
   - 副职业收益（2026-11-26，2026-11-27 调整）：分解师额外 ×10 已取消（与全局倍率收益冲突）；炼金、人偶、附魔 `get_extraction_count` 返回值仍 ×10。大成功率不变。
   - **`Inven_Item::set_add_info`（0x080CB884）是全局写入点**：材料 10~100 钩子必须限定为击杀（`drop_enhance_in_kill`）或世界掉落（`drop_enhance_in_world_drop`，钩 `WongWork::CWorldDrop::generateRandomItem` 0x085383B8）时生效，否则会覆盖分解/商店/任务结果。
   - **直升券钩子的第二参数是槽位不是物品 ID**：`CUser::increase_status(short itemIndex)` / `CUser::use_stackable(short slot, ...)` 都要按槽位取 itemKey，否则券不扣除、用后不消失。
   - 瘟疫/狄瑞吉（2026-11-26）：每日任务 `daily_67_leshphon_vaccine` 奖励暗黑疫苗 `4438×75`；狄瑞吉 Boss `62116` 增加 25 件黑色瘟疫神器池，每件 10% 独立概率。
   - 队列行带 `channel/source_type/attempts/not_before`；两个频道共用队列，轮询时必须避免“没找到角色就判离线”。直达券已改为直标任务，不再创建 `level50_ticket` 队列行。
   - 在线状态：`frida.online_users` 由进入/退出世界钩子维护，TimerDispatcher 每 10 秒扫描当前频道在线用户并清理 stale 行；GM 网页只认 30 秒内心跳，`/api/online` 供 5 秒徽标刷新。
4. **安全**
   - 不要将 3306 / 8080 / SSH 等直接暴露公网；优先 SSH 隧道或 Tailscale。
   - 无密码 VNC 曾启用，已按要求关闭（5902 不再监听）。
   - 涉及物品、等级、邮件群发等改动，先与用户确认。

## 协作约定

- 计划、待办、变更记录统一维护在根目录 **`plan.md`**；完成一项即更新勾选状态与备注。
- 可复用的操作技能/踩坑写入 `docs/skill.md`；每次改动的证据、根因和回滚点追加到 `docs/开发日志.md`。
- 改动生产配置前先备份，并在 `plan.md` 的“变更记录”中留痕。
- 新增脚本/工具遵循现有目录：服务端改动放 `dnf-server`，GM 相关放 `dnf-gm`。