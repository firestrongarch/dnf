# PLAN — 待办、进展与变更记录

> 与 `AGENTS.md` 配套使用；完成一项就更新勾选状态并补充结果。
> 文档导航：`docs/skill.md`（操作技能/踩坑）、`docs/开发日志.md`（时间线/证据/回滚）。

## 已完成（待在线实测）— 主线任务一键完成（frida 队列 + GM 网页）

**需求**：快速完成角色主线任务（含领奖）。

**实现（2026-11-23 已上线）**
1. 数据库队列：`frida.gm_quest_queue`（id / charac_no / quest_ids / status / result），GM 账号已授权该库。
2. frida.js：新增 `gm_quest_poll_body` / `gm_quest_tick` / `api_find_user_by_charac_no`；通过 `setInterval(2000)` + 服务端 TimerDispatcher 双重驱动、节流 2 秒；每次最多处理 30 个任务，剩余回写队列；离线角色标记 `offline`。
3. GM 网页：角色旁新增「任务」按钮，可按等级范围（1~85）提交全部主线任务；弹窗展示队列状态。
4. 任务清单：`/home/fy/ws/dnf-gm/quests.json`，从当前 PVF `n_quest` 解析出的 **881 个 epic（主线）任务**，带等级。
5. 完成逻辑走游戏内置 `clear_doing_questEx`（接取→完成→领取奖励，含客户端刷新、绕过 1 秒反作弊间隔）。

**已验证**
- [x] frida 加载正常（无 SyntaxError），频道正常运行
- [x] 离线角色队列闭环：提交 → 轮询 → `status=3 / result=offline`
- [ ] **在线角色实测**：用户在线时提交小范围（如 Lv1~10）观察任务、奖励、客户端刷新
- [ ] 大批量（全等级段）执行与稳定性回归

**注意**
- 角色必须在线；大批量会产生大量奖励，建议先小范围测试。
- frida.js 备份：`/home/fy/ws/dnf-server/data/frida.js.bak-20261123`。

**风险**
- 批量任务会产生大量奖励与客户端刷新，需分批。
- frida 脚本与镜像版本绑定，改错会影响全服；保留回滚文件。

## 已完成（待在线实测）— 50级直达券（GM 邮件）

**需求**：制作一个消耗品，使用后升到 50 级，并完成 1~50 级全部主线；仅 GM 邮件发放。

**实现（2026-11-24 已上线）**
1. 道具载体：复用 stackable `7912`（原 `Lv50升级礼包`），改为：
   - 显示名 `50级直达券`（`stackable/Stackable.kor.str` 的 `name_7912`）
   - `[account]` 账号绑定、`[stack limit] 1`
   - `[stackable type] [etc]`，移除 booster/package 数据
   - `[increase status type] [expUp] 100` 作为客户端可用占位；真正效果由 frida 处理
   - `[maximum level] 84`、`[minimum level] 1`
2. frida：`CUser::increase_status` + `CUser::use_stackable` 双路径检测 7912；使用后通过正常 `CUser::gain_exp_sp` 循环升到 50 级，然后按角色职业、**直接调用 `WongWork::CQuestClear::setClearedQuest` 标记该职业可完成的 1~49 级主线**，只对未完成的任务累计并补发 `[quest point]` 对应的 QP；不再走 `gm_quest_queue`。
3. QP 数据文件：`/data/quests_1_49_qp_job0~5.txt`，按职业过滤；2026-11-25 起加入常规普通任务，job4（free）367 个任务（284 主线 + 83 普通），QP 合计 1410。全职业文件仍保留作参考。
4. 客户端：guard 已同步新 PVF；GM `items.json` 中 7912 名称已改为 `50级直达券`。
5. 已验证：新 PVF 全量 343,377 个文件 CRC 通过；两频道 `Loading Items Success`；frida 两频道均打印 `level50 ticket hook installed`；GM 已向测试角色 `free` 发送“直标任务版”1 件。

**注意 / 待观察**
- 直接标记不领取任务物品/EXP/金币，不会因任务奖励让等级超过 50；QP 单独补发。
- 7912 已改造成本服专用道具，不要加入掉落池或商店。
- 回滚：`Script.pvf.bak-20261124-step10-level50ticket`、`frida.js.bak-20261124-before-level50ticket`。
- 当时的 PVF SHA-256：`1b3eb484ee357266b5f0777ac86b276614df2b32c0de3aa267afb4f45176c0ee`，大小 `184,480,724`（EXP15 补丁后；当前已随装备卖价改动更新）。

**队列频道修复（2026-11-24 12:35，已由直标方案取代）**
- 现象：free 已到 50 级，但主线队列行被没有该角色的频道（52）抢到并标成 `offline`；另一个行在角色下线前没跑完。
- 修复：`gm_quest_queue` 增加 `channel/source_type/attempts/not_before`；每次批处理锁定当前频道，并增加超时恢复。
- **2026-11-24 19:30 改版**：直达券不再入任务队列，改为直接标记 1~49 主线并补发 QP；旧 queue id `4` 已取消（`status=3 / cancelled_direct_mark`）。

## 已完成（待在线实测）— 60级直升券 + 普通任务（2026-11-25）

**需求**：在 50/60 级升级券中，除主线外也标记常规普通任务。

**实现（2026-11-25 已部署）**
1. 50 券数据 `quests_1_49_qp_job*.txt`、60 券数据 `quests_1_59_qp_job*.txt` 重新生成：包含 epic 主线和 `[common unique]` 常规普通任务。
2. 普通任务只标记完成，不计 QP（这些任务基本没有 `[quest point]`，QP 合计与主线版相同）；排除 `job/`（转职）、`Event/`、`twdf/`（活动）、`Expertjob/`（副职业），避免误标转职/活动任务。
3. 60 券复用 stackable `8331`，改为账号绑定、堆叠 1、`[etc]`、`[expUp] 100` 占位，名称为 `60级直升券`；真实升级/任务逻辑由 frida 处理。
4. frida 支持 `7912`（50）和 `8331`（60）双券；使用后走正常 `gain_exp_sp` 升到目标等级，再按职业标记目标等级以下任务并补 QP；50 券专用队列残留代码和 `EXP_DIAG` 已移除。
5. 新 PVF：SHA-256 `f89c10e7d0460a08807d4f5bf86f8f58d37063d4dddafd945f5b985db3fe0453`，大小 `184,480,716`；全量 343,377 文件 CRC 通过，header/tree CRC 一致；已执行 `sync_client_pvf.sh`，guard manifest 已更新。
6. job4（free）统计：50 券 367 个（284 主线 + 83 普通），QP 1410；60 券 522 个（417 主线 + 105 普通），QP 2106。GM `items.json` 已把 8331 名称改为 `60级直升券`。

**已验证**
- [x] PVF 全量 CRC、header/tree CRC 通过
- [x] 两频道 `Loading Items Success`、`server has been started successfully`
- [x] frida 两频道均打印 `direct ticket hook installed`，无 `EXP_DIAG` 输出
- [x] guard manifest/下载副本更新为 `f89c10e7...`
- [ ] 在线角色 `free` 领取并使用 60 券：升到 60、1~59 主线与常规普通任务完成、QP=2106、重登持久化
- [ ] 50 券对未使用过的角色验证普通任务也会被标记

**注意**
- free 当前 QP 为 1410（284 个 job4 1~49 主线合计）；此前手动设的 350 未保持，疑似重登/存档回写按已完成任务重算。使用 60 券后预计为 2106。
- 转职、活动、副职业任务未纳入本次普通任务标记；如确认需要，再单独调整。
- 回滚：PVF 用 `Script.pvf.bak-20261125-before-60deploy`；frida 用 `frida.js.bak-20261125-before-cleanup60`。

## 已完成（待在线实测）— 装备卖价（2026-11-25）

- 卖价公式：`floor([value] × percent / 1000)`；装备再乘 `当前耐久/最大耐久`，可堆叠物再乘数量。
- 普通装备原 `[value]` ×10，`[percent]` 第一项保持 `200`（20%）；随机属性装备（`CEquipItem::IsRandomOption()`）`[percent]` 第三项 `30→1000`（100%）。
- 结果：普通装备卖价约为原来的 10 倍；随机属性装备约为原来的 333 倍。
- 共修改 27,225 个装备文件、28,232 个 `[value]` 字段；新 PVF SHA-256 `2411523e223e11d98d1e0ea1f9ddc83f8126a4bf593877bfdf7a797abad8de14`，大小 `184,480,716`。
- 全量 CRC 通过；两频道启动成功；guard 已同步新哈希。未修改 `[price]`、`[repair price]`。
- [ ] 在线卖一件普通装备和一件随机属性装备，确认客户端显示、服务器入账和耐久比例。
- 回滚：`Script.pvf.bak-20261125-before-value10-live`（替换前当前版本）、`Script.pvf.bak-20261125-before-value10`。

## 已完成（待在线实测）— 材料 ×100 + 远古 Boss 额外装备（2026-11-26）

- 服务端 frida 新增：
  - `CParty::kill_monster`：记录击杀上下文、判断远古 Boss。
  - `Inven_Item::set_add_info`：击杀期间把 `[material]` 类型物品数量改为 **100**（要求击杀者等级 ≥50）。
  - `CParty::drop_item_gm`：在地图上直接生成 Boss 额外装备。
- 规则：
  - 击杀掉落不再判断角色等级：只要物品在 `/data/material_ids.txt` 的 571 个 `[material]` 白名单内，数量随机 **10~100 个**。
  - `3187 灵魂晶石`、`3332 无尽的永恒`、`3205 泰拉石` 也走同一白名单随机规则。
  - 只按材料 ID 白名单匹配，不再用 `GetItemType()==1`，避免误改 recipe/quest 等 type 1 物品。
  - 机械牛及其他远古 Boss：按击杀者基础职业随机掉一件泰拉石武器。
  - 虫王（61143）：`20133` / `22128` / `24137` 三件首饰各 **10%** 独立概率掉落。
  - 其余远古 Boss 目前也使用“按职业随机泰拉石武器”作为通用装备掉落；如要专属装备，需再给 Boss→装备清单。
- 验证：frida 两频道均打印 `drop enhancement hooks installed`；两频道启动成功；未改 PVF，不需要客户端更新。
- [ ] 实测：50+ 地图材料是否为 100；远古 Boss 是否额外掉装备；虫王三首饰概率；确认 Boss 房判定。
- 回滚：`frida.js.bak-20261126-before-material-bossdrops`。

## 已完成（已实测）— 四职业分解/提取收益 ×10（2026-11-26）

- 服务端 frida `hook_profession_yield_10x`：
  - **分解师实际链路**：`DisPatcher_DisJointItem::_disjoint` → `DisJoint::GetResult(0x084733F6)` 从结果表现算数量 → 再生成物品。钩子在 `GetResult` 返回后把结果结构体主产物数量（+0）与附加数量（+4）×10。
  - `CDisjointer::get_disjoint_result_`（0x085D234A）只用于预测/预览，实际分解不走它；保留为诊断。
  - 炼金术士 / 人偶师 / 附魔师：`get_extraction_count` 返回值 ×10。
- 不改大成功率（9%/5%），不改提取结果表/PVF，不改客户端。
- 关键坑：材料 10~100 的 `Inven_Item::set_add_info` 钩子若不加范围限制，会把分解产出（3033/3034/3166 都在白名单）随机覆盖成 10~100，表现为“分解 ×10 时有时无 / 重登回默认”。现已限定只在击杀或世界掉落时生效。
- [x] 已实测：分解装备后产物按 ×10 入包，重选角色后仍在。
- [ ] 待测：炼金/人偶/附魔提取 ×10、分解师大成功分支。
- **2026-11-27 调整**：分解师额外 ×10 已取消（与全局倍率收益冲突，避免双重叠加）；炼金/人偶/附魔提取 ×10 保留。
- 回滚：`frida.js.bak-20261126-before-profession-yield10`、`frida.js.bak-20261126-before-disjoint-getresult`、`frida.js.bak-20261126-before-gatefix`。

## 已完成（待在线实测）— 瘟疫每日 75 + 狄瑞吉 25 件池（2026-11-26）

- 每日任务 `n_quest/northmyre/leshphon/daily_67_leshphon_vaccine.qst`：
  - 名称「远古 - 暗黑疫苗」，奖励由 `[4438, 2]` 改为 `[4438, 75]`。
  - 黑色瘟疫套装每件需要 `4438 × 75`，一套 5 件共 375 个，因此每日奖励改为 75 后约 5 天一套。
- `frida.js` 在狄瑞吉 Boss（怪物 ID `62116`）额外掉落池加入 25 件黑色瘟疫神器：
  - 5 套 × 5 件：10190/12187/14171/16163/18171、10559/12556/14547/16545/18555、10963/12957/14953/16946/18955、11344/13343/15334/17328/19335、11700/13699/15698/17692/19700。
  - 每件按 **10% 独立概率** 随机掉落；当前只挂狄瑞吉 Boss，不改其他 Boss 逻辑。
- PVF SHA-256：`e35d20baa86846506c8b1ef10920e905032d77fd718d582b63101a50da5ca54c`，大小 `184,480,716`；全量 343,377 文件 CRC 0 错误。
- 两频道已启动成功，frida 加载 `drop enhancement hooks installed` / `profession yield x10 hooks installed`；guard 待同步。
- [ ] 实测每日任务是否给 75 个；狄瑞吉是否从 25 件池掉落；确认 10% 每件是否符合预期。
- 回滚：`Script.pvf.bak-20261126-before-daily75-live`、`frida.js.bak-20261126-before-diregie-10`。

## 已完成（摘要）

- [x] 服务端部署：Docker 29 + seccomp、debian13-qf1031 镜像、开机自启
- [x] Tailscale 组网：`<Tailscale IP>:5505`，朋友通过共享设备加入
- [x] GM 网页 `/home/fy/ws/dnf-gm`：账号/角色搜索、点券/代币发放（走存储过程、UID 记账）、邮件发送装备
- [x] 物品库 `items.json` 由当前 PVF 解析生成（74,814 件，装备/材料分类）
- [x] 掉率调整（普通图，全难度行统一）：
  - 装备判定：紫 55%（原 5.5%）、粉 1%（原 0.01%，累计 ×100）
  - 翻牌：紫 10%、粉 10%
  - BOSS 怪物类型掉率倍率 ×10（6.6→66、16.8→168、4→40）
  - 同桌硬币（8388）世界掉落概率 ×10（3 级以上 830→8300）
- [x] 罐子特殊物品概率 ×50（236 个标准罐；例：土罐鬼剑士 0.347%→17.36%、金罐 0.338%→16.91%；9 个特殊占比>2% 的罐子按规则跳过：黄金哥布林、恶魔诱惑、英雄罐等）
- [x] 主线任务一键完成：frida 队列（`frida.gm_quest_queue`）+ GM 网页「任务」按钮 + 881 个主线任务清单
- [x] PVF 重打包流程：文件 CRC/加密树/header 校验（踩坑与修复见 AGENTS.md）
- [x] 建立 `docs/skill.md`（操作技能/踩坑）与 `docs/开发日志.md`（时间线/根因/回滚）
- [x] 客户端 PVF 哈希校验登录拦截：外部 5505 guard、容器 gate 内部 5506、客户端 `dnf-pvf-guard.exe`
- [x] guard 自动更新 PVF：服务端提供 manifest/下载，客户端启动时校验并原子替换
- [x] 40 件 NPC/APC 装备加入深渊随机池（补 `[creation rate] 500`，3 件移除 boss drop 分类，完整重排 PVF；运行时确认 rate=500/special=0）
- [x] GM 管理面板新增 ZeroTier 连接状态卡：本机节点/网络、LEAF 用户/控制器节点、直连/中继、延迟、路径、最近收包，10 秒自动刷新
- [x] GM 管理面板显示账号/角色在线状态：`frida.online_users` 心跳表 + `/api/online`，搜索页在线/离线徽标每 5 秒刷新
- [x] VNC（TigerVNC+XFCE 5902）安装验证后按要求关闭并清理

## 待验证 / 跟进

- [ ] 进深渊实测 40 件 NPC/APC 装备是否按等级掉落（重点看对应等级段）
- [ ] 用户/队友安装新版 `dnf-pvf-guard.exe`，验证自动更新 PVF、guard 启动登录、旧客户端被 403 拒绝
- [ ] 用 guard 自动更新客户端 PVF，验证 HP 10 倍、EXP 初始 15 倍与 NPC 深渊掉落
- [ ] 用户实测击杀/通关 EXP 是否达到初始 15 倍；已抓到 GSDF Lv39 神殿外围 diff=2：base440→total7920→实际入账494，约 6.2%（等级差惩罚），并非倍率未生效
- [ ] 用户实测普通掉落是否 10 倍；若不变，检查全局 `SetItemDropRate` 覆盖路径（看粉装/硬币，不看白装）
- [ ] 测试角色 `free` 领取并使用新版 8331「60级直升券」：检查是否升到 60、只标记本职业 1~59 主线+常规普通任务（free/job4 为 522 个）、QP 是否为 2106 并重登持久化
- [ ] 确认 50 券新数据对未使用过的角色也能标记 1~49 普通任务；若已有部分任务完成，只对未完成任务补 QP，不重复叠加
- [ ] 确认 free 当前 QP=1410（手动设 350 未保持）是否符合预期；若希望体现已花 QP，需要单独做扣除/补偿逻辑
- [ ] 实测卖店价格：普通装备应约为原来的 10 倍；随机属性装备约 333 倍；检查客户端显示金额与服务器入账一致
- [ ] 实测材料 ×100、远古 Boss 额外装备、虫王三首饰概率和 Boss 房判定；如其他 Boss 需要专属装备，补充 Boss→装备清单
- [ ] 清理 GM 静态目录里的临时客户端 PVF 下载链接
- [ ] 翻牌总是同一件粉装——研究按等级的翻牌物品池，必要时扩充
- [ ] 普通图紫装体感验证；若仍无感，做“临时 100% 紫装 + 掉率拉满”对照测试
- [ ] 梵风衣（10053，rarity=3 神器）发放验证（低等级粉装，按等级池才出）
- [ ] 外网 SSH：宿主机装 Tailscale，或容器子网路由 `--advertise-routes=<局域网网段>/24`
- [ ] GM 网页是否收敛为仅监听 127.0.0.1（配合 SSH 隧道）

## 已完成（待在线实测）— 70级直升券（2026-11-26）

- 需求：新增 70 级一键升级券。
- 实现：
  1. 复用 stackable `8267`（`stackable/event/comeback/event_8267.stk`，原活动空壳道具），名称 `70级直升券`（`stackable/stackable.kor.str`）；`[minimum level] 1`、`[maximum level] 84`、`[stack limit] 1`、`[etc] 1`、`[expUp] 100` 占位。
  2. frida `DIRECT_TICKETS` 增加 8267 → 70 级 / `quests_1_69_qp_job`；使用后走 `gain_exp_sp` 升到 70，再标记 1~69 任务并补 QP。
  3. 任务数据 `quests_1_69_qp_job{N}.txt`（生成脚本 `data/gen_quests_1_69.py`）：epic + `[common unique]`，排除 `job/Event/twdf/Expertjob`，等级下限 ≤69。job4：691 个/QP2930（60 券为 522/QP2106）。
- 为什么不新增 8347：`stringtable.bin` 中键名与路径串共用 offset 条目、尾部还有 PVF 生成器元数据，追加字符串会让所有 `.lst` 解析失败。
- 验证：PVF SHA-256 `303a2da5bee4f59f44bdca9f827dc596d670f1db87901b8fba942bac4ac85aa0`（大小 184,480,752，tree CRC `0x9d26da8c`），全量 343,377 文件 CRC 0 错误；两频道 `Loading Items Success` / `started successfully`，frida 各一套 hook；guard 与 GM 物品名已同步。
- [ ] 在线角色使用 8267：确认升到 70、1~69 任务完成、QP 2930、重登持久化。
- 回滚：`Script.pvf.bak-20261126-before-70ticket`、`frida.js.bak-20261126-before-70ticket`。

## 已完成（待在线实测）— 同桌硬币 10~100 + 三档领主券掉落（2026-11-26）

- 同桌硬币 8388 走 `Etc/WorldDrop.etc` 世界掉落（概率 41%、数量固定 1），不在怪物 `[item]` 里；frida 用独立标志 `drop_enhance_in_world_drop`（钩 `WongWork::CWorldDrop::generateRandomItem` 0x085383B8）区分世界掉落，与击杀标志一起限定 `Inven_Item::set_add_info` 钩子的作用范围；白名单材料（含 8388）在击杀、世界掉落、**任务击杀材料收集**三种场景下按原数量 × 随机 1~20（不超过堆叠上限），分解/商店/合成不受影响。
- 远古 / 魂·远古 / 异界 三档领主（18 个 ID，按 PVF boss map 核对）击杀后在 `checkBossRoom` 内各 10% 概率随机掉 1 件：8267 70级直升券、8237 +12 增幅券、8324 +13 增幅券、8380 +12 强化券、7814 +13 强化券、8378 强化保护券（本版本没有增幅保护券）。
  - **2026-11-27 修正**：`checkBossRoom` 实为地图终点判定，已移除；魂·悲鸣 61756、魂·卡勒特 61136、异界哥布林 61809、鹰犬 61416 已补入，详见下方 2026-11-27 条目。
- 原泰拉石武器 / 虫王首饰 / 狄瑞吉瘟疫池逻辑不变。
- 三档领主额外再各 10% 独立掉 `1204 TP+1技能书`（`TICKET_BOSS_EXTRA_DROPS`），与 6 种券互不叠加。
- 印章：所有“印章”道具已加入白名单（571→581），含任务/配方/副职业材料类印章；440300 为非堆叠装备，不适用。
- [x] 已实测：材料掉落数量正常。
- [ ] 待测：三档领主 10% 掉券 / TP 书。
- 回滚：`frida.js.bak-20261126-before-ticket-bossdrops`。

## 已完成（待在线实测）— Boss 额外池修复 + 深渊史诗 ×10 + 血量减半 + 70 券槽位/全难度解锁（2026-11-27）

- **Boss 额外池修复**
  - 根因：`CParty::checkBossRoom()` 内部是 `CBattle_Field::check_end_point()`（当前坐标 == 地图终点），远古/魂图/异界很多 boss 房不是终点，导致整个额外池被跳过；此外魂·悲鸣 boss 实际是 `61756`（旧表写成 61757）、魂·卡勒特 `61136` 和异界哥布林王国 `61809`/兰蒂卢斯鹰犬 `61416` 漏配。
  - frida 已移除 `checkBossRoom` 门槛，改为按 `TICKET_BOSS_IDS` / `ANCIENT_MONSTER_IDS` 的 boss 怪物 ID 直接触发（保留 party+怪物 ID 2 秒去重）；补全上述 4 个 ID，并把 `1084/1085/61001/61278/61614/61628` 加入远古泰拉石武器池。**2026-11-27 后续纠正：`CParty::kill_monster args[2]` 是地图 UID，改钩 `CBattle_Field::kill_monster` 读 `map_monster+0xc`；`ANCIENT_MONSTER_IDS` 已删除，泰拉石只认牛头械王 `17`。**
  - 三档领主额外池新增 **SP+20 技能书 `1038`**（独立爆率）；TP+1 技能书 `1204` 仍为独立爆率。
  - 额外池爆率按副本难度：难度 1~5 为 **10% / 12.5% / 15% / 17.5% / 17.5%（最高档封顶）**；券共享随机池、TP 书、SP 书都按该难度爆率判定。
  - **约定：以后新增额外池物品除非特殊说明，默认独立爆率**（放入 `TICKET_BOSS_EXTRA_DROPS`），不加入共享随机券池。
  - 日志新增 `boss extra pool matched: boss=... type=ticket diff=... rate=...%`，便于实测确认。
- **深渊史诗 ×10**
  - `etc/itemdropinfo_monster_hell.etc` 的 `[basis of rarity dicision]` 两组分布：史诗(rarity 4)区间由 35,000/1,000,000（3.5%）调到 350,000（35%）；第二组由 1,500（0.15%）调到 15,000（1.5%），均严格 10 倍；神器(rarity 3)区间保持原宽度，阈值仍递增。
- **深渊第 2/3 件史诗各 20%**
  - frida 钩 `CMonsterDrop_Hell::generateSpecificItem`（0x08535726），统计同一轮（同一 CParty，60 秒窗口）结果向量中的史诗数量。
  - 第 1 件史诗走原概率；检测到已有 1 件时，20% 独立补第 2 件；已有 2 件时，20% 独立补第 3 件。
  - 补件由 `CItemGenRateTable::chooseItem(rarity=4)` 从当前深渊等级池选一件，再用 `CParty::drop_item_gm` 掉落；日志 `hell epic bonus: slot=2/3`。
- **全难度血量 -50%**
  - 三张 `monsterapcdifficultybonus.tbl` 的 `[dungeon party balance]` 第 5 行由 `10/20/25/50/50` 改为 `5/10/12.5/25/25`（相对初始血量 10 倍 → 5 倍）。
- **70 级直升券解锁槽位**
  - 70 券使用后除标记 1~69 任务外，调用 `CUserCharacInfo::SetCurExpEquipSlotStat` 把 `add_slot_flag` 置为 `3`（bit0 辅助装备 / bit1 魔法石；**2026-11-27 纠正：不是 `add_equipslot_flag`**），并发送 `MSG_EXPAND_EQUIPSLOT_FLAG_UPDATE`（header 1/0x18E）立即刷新客户端；同时写 `charac_stat.add_slot_flag` 持久化。
  - 当前 GSDF（charac_no=2）已在数据库直接置为 3；`free`/`Rain` 未改动。
- **所有副本难度直接解锁**
  - frida 在角色进入世界后调用 `CDungeonClear::addClearedDungeon`，把 `/data/dungeon_ids.txt`（333 个副本 ID）全部标为难度 5（普通~英雄），再 `CUser::SendDungeonClearList` 通知客户端，并触发 `charac_inven_expand/member_dungeon` 存盘。
  - 已先把现有 `member_dungeon`（m_id 1/2）写为 333 个 `id|5`；新账号首次登录由 frida 注入。
- **PVF**
  - 等长原位修改，未移动数据区；新 SHA-256 `ab78bae01a8d6de3ca10c28e6824bf4b94a89716d1275a547e606093b8847fff`，大小 `184,480,752`；全量 343,377 文件 CRC 0 错误。
  - 服务端两频道 `Loading Items Success` / `started successfully`；frida 两频道均加载 `direct ticket hook installed` / `drop enhancement hooks installed` / `profession yield x10 hooks installed`；guard 已同步新哈希。
- [ ] 实测：三档 boss 击杀日志出现 `boss extra pool matched` 且掉券；深渊史诗体感约 10 倍；普通/冒险/勇士/王者/英雄血量减半；GSDF 重登后辅助装备/魔法石槽出现；所有副本可选全部难度。
- 回滚：`Script.pvf.bak-20261127-before-hp50-epic10`、`frida.js.bak-20261127-before-bossfix-diffunlock`。

## 已完成（待在线实测）— 普通图粉装 30% + 赛丽亚商店（2026-11-27）

- **普通图粉装 30%**
  - `etc/itemdropinfo_monseter.etc`、`etc/itemdropinfo_monseter_extra.etc`、`etc/itemdropinfo_object.etc` 的 `[basis of rarity dicision]` 4 组统一：
    - 紫（稀有）55% → 26%
    - 粉（神器）1% → 30%
    - 白/蓝与史诗区间不变
  - 远古图普通怪物走同一套 `CMonsterDrop` 稀有度表，普通粉装同样为 30%；远古 Boss 的 `etc/independent_drop.etc` 专属掉落是独立概率表，不按普通图稀有度计算。
- **赛丽亚商店**
  - `itemshop/equipmentshop7.shp` 新增 16 件商品：
    - 人偶 10 个：流浪佣兵奈扎特、罗莎布雷克、蕾娜、后巷的杰克成、可爱的哈尼、28号、阿甘左、G.S.D、臭水沟公主·帕丽丝、痛苦的魔皇，各 **1,000,000** 金币。
    - 奶爸人偶：伟大的杜尔夫召唤书 `8351`（APC 20404，圣职者治疗辅助），**1,000,000** 金币。
    - 深渊派对邀请函 `3330`、挑战书 `3331`，各 **50,000**。
    - 斗神之吼秘药 `2600656`、霸体护甲药水 `2600022`、精神刺激灵药 `2600021`，各 **50,000**。
  - 价格写入对应 `.stk` 的 `[price]`；因 `.stk`/`.shp` 长度变化，完整重排 PVF 数据区。
- **PVF**
  - 大小 `184,480,984`，SHA-256 `afd7c489b332e1d3aa4d2fd317742d3bad2be8d3c7c17c43f6d8a6667f3f5127`，全量 343,377 文件 CRC 0 错误，数据区无 gap。
  - 两频道 `Loading Items Success` / `started successfully`，frida 正常加载；guard 已同步新哈希。
- [ ] 待实测：普通图/远古图粉装体感 30%；赛丽亚商店新商品可见且扣金币正确。

## 已完成（待在线实测）— 原始血量 + Boss ID 修复 + 三档概率 + 新独立池 + 槽位/70 券（2026-11-27/28）

- **Boss 模板 ID 取参修复**
  - 根因：`CParty::kill_monster` 的 `args[2]` 是**地图 UID**，不是怪物模板 ID；此前按它匹配 boss 白名单，导致额外池整体不触发。
  - 改为钩 `CBattle_Field::kill_monster`，在 `onLeave` 读 `map_monster+0xc` 才是真正的怪物模板 ID；`CParty::kill_monster` 只保存 party/killer/UID。
  - 已实测：击杀狄瑞吉 `62116` 掉黑色瘟疫防具，日志 `drop enhance kill ... monster=62116`。
- **泰拉石只认牛头械王**
  - `TERRA_WEAPON_BOSS_IDS = { 17: 1 }`；删除 `ANCIENT_MONSTER_IDS` 泛匹配，避免所有小怪都掉泰拉石。
  - 牛头械王 `17`、虫王 `61143` 只走各自专属池，不参与通用券/额外池；狄瑞吉 `62116` 在 `ANCIENT_BOSS_IDS` 中，走固定瘟疫池 + 通用池。
- **血量恢复原始值**
  - 三张 `monsterapcdifficultybonus.tbl` 的 `[dungeon party balance]` 第 5 行由 `5/10/12.5/25/25` 恢复为干净 PVF 的 `1/2/2.5/5/5`（普通/冒险/勇士/王者/英雄），不再额外乘倍率。
  - 等长原位 float 替换，只重算文件/树/header CRC；新 PVF SHA-256 `a430e5af...`，大小 `184,480,984`。
- **Boss 额外池三档概率**
  - 基础（远古）难度 1~5：`10% / 12.5% / 15% / 17.5% / 17.5%`（`TICKET_BOSS_DROP_RATES = [0,100,125,150,175,175]` 千分比）。
  - 异界 `OTHERVERSE_EXTRA_RATE = 50`（+5 个百分点）：`15/17.5/20/22.5/22.5%`。
  - 魂图 `SOUL_EXTRA_RATE = 100`（+10 个百分点）：`20/22.5/25/27.5/27.5%`。
  - 券池、主额外池每件、附魔宝珠、灿烂徽章均按同一 `rd.rate` **各自独立判定**；三国礼盒已于 2026-11-30 删除。
- **主额外池**
  - `TICKET_BOSS_EXTRA_DROPS`：TP+1 `1204`、SP+20 `1038`、同桌硬币 `8388 ×100`、纯净的增幅书 `1286`、优质便携式分解机 `2600548 ×20`。
  - 数量 >1 的物品由 `CBattle_Field::drop_item` 钩子把 `map_item+0x17` 改为目标数量，生成一个**地面堆叠，不进背包**。
- **新增独立池**
  - 毕业附魔宝珠 26 件（`ENCHANT_BEAD_DROPS`），命中后随机 3 件（不重复），分别掉落。
  - 顶级灿烂徽章 16 件（`TOP_EMBLEM_DROPS`，红/蓝/绿/黄），命中后随机 3 件（不重复），分别掉落。
  - 三国名将礼盒 `SANGUO_BOX_DROPS = [10008769, 10008770]`：2026-11-30 已删除，不再掉落。
  - 当前 PVF 没有宠物附魔宝珠，未添加宠物附魔。
- **槽位字段纠正**
  - 正确字段是 `taiwan_cain.charac_stat.add_slot_flag`（不是 `add_equipslot_flag`）；bit0 辅助装备 / bit1 魔法石。
  - GSDF（charac_no=2）、Rain（charac_no=3）已置 3；登录日志 `login equip slot stat: charac_no=2 stat=3`。
  - 70 券仍通过 `CUserCharacInfo::SetCurExpEquipSlotStat` 置位并发 `MSG_EXPAND_EQUIPSLOT_FLAG_UPDATE`（header 1/0x18E）。
- **70 券同步生效/消耗**
  - 70 券被客户端当 stat book 走 `CUser::increase_status`；改为在 `onLeave` 同步生效，并主动 `CInventory_delete_item` 删除物品，避免延迟 apply 导致客户端超时掉线。
  - `CUser::use_stackable` 路径原函数已消耗物品，只生效、不重复删除。
- **PVF**
  - 新 SHA-256 `a430e5afb0d57005e3bc5aa02b50dbdddd3a4eb0f37d276453a46aed94915d73`，大小 `184,480,984`；全量 CRC 校验通过，两频道启动成功，guard 客户端副本/`expected_sha256` 已同步。
- [ ] 实测：附魔宝珠/灿烂徽章实际掉落（每次随机 3 件）；硬币地面 `×100`；70 券消失/不掉线；GSDF 槽位显示。
- 回滚：`Script.pvf.bak-20261127-before-hp-original`、`frida.js.bak-20261127-before-bossid-ticket-slot`。

## 已完成（待在线实测）— 赛丽亚商店第二批（2026-11-28）

- 商店：`itemshop/equipmentshop7.shp`（Seria 的 `[item shop] 15`）。
- 新增 11 件，统一 **50,000** 金币：
  - 鹰眼药剂 `2600019`
  - 燃烧瓶 `6005`
  - 爆弹 `6012`
  - 神秘世界的玩具 `2600257`
  - 天空树果实 `6004`
  - 狂龙之吼 `1025`（当前 PVF 没有“神龙之吼”，取同效果的狂龙之吼）
  - 睡眠贝肉 `1061`
  - 火蜥蜴药水 `1017`
  - 雪杰克药水 `1018`
  - 暗黑倾向药剂 `1082`（当前 PVF 没有“暗黑药剂”，取暗属性药剂）
  - 邪恶药剂 `1072`
- 价格写入对应 `.stk` 的 `[price]`；`2600019`、`2600257` 原本没有 `[price]`，按锚点插入在 `[move wav]` 前。
- 完整重排 PVF 数据区；相对上一版只有 **12 个文件**内容变化（11 个 `.stk` + 商店 `.shp`）；全量 343,377 文件 CRC 0 错误，数据区无 gap。
- 新 PVF：大小 `184,481,056`，SHA-256 `8d09572e01020bf30f19e4dcfaaf28b7add97bd8c801f88d4ebb18864ede3f69`，相对原始备份修改 27,502 个文件。
- 两频道 `Loading Items Success` / `started successfully`；guard 客户端副本与 `expected_sha256` 已同步。
- [ ] 待实测：商店 11 件商品可见、价格 50,000、购买扣款与发货正常。
- 回滚：`Script.pvf.bak-20261128-before-seria-shop2`。

## 已完成（待在线实测）— 赛丽亚商店第三批：50 级传承装备（2026-11-28）

- 商店：`itemshop/equipmentshop7.shp`（Seria 的 `[item shop] 15`）。
- 上架 56 件，统一 **1,000,000** 金币：
  - **50 级传承防具 25 件**：神圣的战争女神 5 套 × 5 件
    - 薄纱 `10113/12111/14101/16087/18092`
    - 狼皮 `10489/12489/14480/16479/18484`
    - 黑陶 `10886/12886/14877/16877/18882`
    - 墨钢 `11286/13286/15277/17277/19282`
    - 钛钢 `11655/13654/15650/17650/19654`
  - **50 级传承首饰 3 件**：神圣的斗魔命运 `20103` 胸坠 / `22102` 手链 / `24104` 戒指
  - **50 级传承武器 28 件**：鬼剑士 5、格斗家 5、神枪手 5、魔法师 5、圣职者 5、暗夜使者 3；只上架普通版本，不含 `[活动]` 重复版本
- 价格写入每个 `.equ` 的 `[price]`（从原价改为 1,000,000），并插入商店 `[sell item]`。
- 完整重排 PVF 数据区；相对上一版有 **57 个文件**内容变化（56 个 `.equ` + 商店 `.shp`）；全量 343,377 文件 CRC 0 错误，数据区无 gap。
- 新 PVF：大小 `184,481,336`，SHA-256 `8ec0b3e4c539c9e0a3d0685e5f3ae94bbf12fc1949c5c8d89d4c792ec645a0ef`。
- 两频道 `Loading Items Success` / `started successfully`；guard 客户端副本与 `expected_sha256` 已同步。
- 注意：50 级传承防具的护肩/腰带/鞋子有部分散件最低等级为 45/50，属于套装的一部分；50 级角色可正常使用。
- [ ] 待实测：56 件商品显示、价格 1,000,000、购买扣金币/发货正常。
- 回滚：`Script.pvf.bak-20261128-before-seria-shop3`。

## 已完成（待在线实测）— 70 券 SP/消耗 + 独立掉落 + 落点分散（2026-11-30）

- **70 级直升券 SP 异常**
  - 根因：`CUser::gain_exp_sp(int, int&, int&, ...)` 的 `int&` 是 SP/SFP 累加输出；`api_CUser_gain_exp_sp` 之前用 `Memory.alloc(4)` 未清零，`_check_level_up` 把未初始化值当已有值累加，SP 变成 `0x01000000+`（如 `16777231`）。
  - 修复：每次调用前 `a2.writeInt(0); a3.writeInt(0);`，并记录 `gain exp sp: exp=... sp=... sfp=...`。
  - 数据修复：charac_no=4（剑圣，71 级）`remain_sp/remain_sp_2nd` 恢复为 71 级总 SP `7680/7680`；Rain（charac_no=3）恢复为 `255/3450`。
- **70 券使用后不消失**
  - 根因：直接 `CInventory::delete_item` 只删服务端对象，不发客户端刷新包，也不立即存库；客户端仍显示，重登可能复活。
  - 修复：删除成功后调用 `CUser::SendUpdateItem(user, 1, 0, slot)` 和 `CUser::SaveInventory(user)`。
- **Boss 券池全部独立**
  - `TICKET_BOSS_DROPS` 从“1 次共享 roll，随机 1 件”改为 6 件逐件独立 roll：70 券 `8267`、+12/+13 增幅 `8237/8324`、+12/+13 强化 `8380/7814`、强化保护券 `8378`。
  - 主额外池 5 件原本就是逐件独立；宝珠/徽章改为各自池内随机 3 件（不重复）、分别掉落；三国礼盒已删除。
- **宝珠/徽章随机 3 件，删除三国礼盒**
  - `ENCHANT_BEAD_DROPS` / `TOP_EMBLEM_DROPS` 命中后用 `pick_random_unique(pool, 3)` 取 3 件不同物品，再逐件 `drop_enhance_drop`，每件 1 个、各自独立落点。
  - 不再使用 `drop_enhance_drop_count(..., 3)` 生成“同一个物品 ×3”的地面堆叠。
  - 顺手把 `drop_item` 钩子读取 `map_item+0x12` 的 `&0xffff` 去掉，按 32 位 item id 比较；避免后续高 ID 物品的堆叠重写失效（硬币/分解机仍走该钩子）。
  - 删除 `SANGUO_BOX_DROPS` 及 `sanguo box drop` 判定；三国名将礼盒不再从 Boss 额外池掉落。
- **掉落落点分散**
  - `CParty::drop_item_gm` 在 `0x85A75A1` 处把固定通知坐标 300/240 写入栈；新增钩子仅在本脚本触发 Boss 额外掉落时随机偏移 ±80，避免多件全叠在同一点。
- **验证**
  - `frida.js` 通过 esprima 语法检查；两频道 `direct ticket hook installed` / `drop enhancement hooks installed`，`Loading Items Success`，均 ready。
  - [ ] 待实测：70 券 SP 正确、券立即消失、重登不复活；券池多件独立掉落；多件掉落落点分散。
- 回滚：`frida.js.bak-20261130-before-ticket-sp-independent`；数据库 `skill_bak_20261130_before_spfix.sql`。

## 已完成（待在线实测）— 异界礼盒 + 材料/分解 10x（2026-11-30）

- **异界 Boss 礼盒池**
  - 新增 `OTHERVERSE_BOX_TYPES`，3 种礼盒：2期勇者套装礼盒(防具) `8382`、3期勇者套装礼盒(防具) `8383`、2期勇者套装礼盒(辅助/魔法石) `8670/8671`。
  - 仅对现有异界 Boss 池（`OTHERVERSE_BOSS_IDS`，5 个最终 Boss）生效；命中后随机 1 种，概率沿用 `rd.rate`，即 15% / 17.5% / 20% / 22.5% / 22.5%。
  - 日志 `otherverse box drop`。
- **异界材料 10x**
  - `OTHERVERSE_MATERIAL_IDS`：异次元碎片 `3311`、恶魔结晶 `3290`（含 `3287/3288/3289`）、异界的记忆碎片 `3293`、浓缩的异界精髓 `3245`、异界之痕 `8041`、来自异界的怨恨 `4327/3222`、异界气息净化书 `1183`、异次元气息 `1254-1257/4735-4738`、扭曲的异次元结晶 `4342/4485`、混沌魔石 `3228/3229`、异次元荧光溶液 `3302`。
  - 在 `CBattle_Field::drop_item` 地面掉落钩子中固定 ×10；`set_add_info` 对异界材料跳过，避免与随机 1~20 叠加；仍受堆叠上限约束。
  - 日志 `otherverse material x10`。
- **分解异界装备 10x**
  - 新增 `otherverse_equipment_ids.txt`：从 `etc/independentdrop/*.etc` 与克伦特商店收集 **7,710** 件异界装备 ID。
  - 新增 `DisJoint::GetResult`（`0x084733F6`）和 `expert_job::CDisjointer::get_disjoint_result_`（`0x085D234A`）钩子；仅对白名单装备，把 `DisJointResult` 的 main/extra/big 数量 ×10。
  - 日志 `otherverse disassemble x10`；结果指针/数量做去重，避免两条路径重复 ×10。
- **验证**
  - `frida.js` 通过 esprima 语法检查；两频道热加载 `otherverse disassemble x10 hooks installed, equipment_ids=7710`，均 ready。
  - [ ] 待实测：异界最终 Boss 掉三种礼盒；`3311/3290` 等材料 10x；分解异界装备输出 10x。
- 回滚：`frida.js.bak-20261130-before-otherverse-box-material10x`。

## 已完成（待在线实测）— 镇魂图 10x + Boss 惊喜掉落 + 时空之门修复（2026-12-01）

- **镇魂图 10x 毕业**
  - 魂图 Boss 额外池新增惊喜掉落：`镇魂之石 10000204 ×10`，概率沿用当前额外池 `rd.rate`，即 20% / 22.5% / 25% / 27.5% / 27.5%。
  - 一次清完 7 个魂图 Boss，期望约 14~19 个镇魂之石；相比每日任务 1~2 个，约 10 倍毕业速度。
  - 释魂升级材料 `灵魂之痕 / 上级元素结晶 / 无色大晶体` 仍享受已有材料倍率。
- **时空之门误掉修复**
  - 根因：`61614/61628` 是 `TimeGate/OldScreamingCave` 的怪物，被列入 `ANCIENT_BOSS_IDS`；Boss 额外池只按怪物模板 ID 触发，导致时空之门普通图也掉增幅券、硬币、礼盒等。
  - 修复：从 `ANCIENT_BOSS_IDS` 移除 `61614/61628`；新增 `CBattle_Field::get_dungeon_index`（`0x0822D0D8`）读取副本索引，`TIME_GATE_DUNGEON_IDS`（`70~77`、`515/518`、`10001/10002`）直接跳过 Boss 额外池。
  - 日志：`boss extra pool skipped: timegate dungeon=... boss=...`（最多 20 条）。
- **验证**
  - `frida.js` 通过 esprima 语法检查；两频道热加载 `drop enhancement hooks installed` / `otherverse disassemble x10 hooks installed`，均 ready。
  - [ ] 待实测：魂图 Boss 掉 `镇魂之石 ×10`；时空之门普通图不再掉增幅券/硬币/礼盒；魂图/异界/远古额外池仍正常。
- 回滚：`frida.js.bak-20261201-before-soul-surprise-timegate`。

## 变更记录

- **2026-11-22**：完成部署与 Tailscale；GM 网页上线；掉率一阶段（紫/粉 ×10）与二阶段（粉再 ×10）；PVF 首改因 CRC 校验启动失败，已回滚并按正确流程重打包上线。
- **2026-11-23**：组网切换为 ZeroTier（网络 ID 与服务端 ZT IP 已脱敏，Tailscale 因队友 300ms 中继停用备用）；4 组品级行统一为紫 55%/粉 1%；BOSS 倍率 ×10；同桌硬币 ×10；罐子特殊物品 ×50（236 个）；主线任务一键完成功能上线（frida 队列 + GM 网页，881 个任务，离线闭环已验证）；容器资源上调为 4 核/6G/3G shm（原 2 核/2G/2G，内存打满与 swap 导致卡顿，memory.events max 994→0）；安装 VNC 后按用户要求关闭；建立 AGENTS.md / plan.md。
- **2026-11-23（血量/经验）**：三张 `monsterapcdifficultybonus.tbl`（全局/塔/四国）第 5 行血量比率由 `[1.0,2.0,2.5,5.0,5.0]` 改为 `[5.0,10.0,12.5,25.0,25.0]`（普通/冒险/勇士/王者/英雄全部 ×5）；`etc/serverparameter.etc` 的 `[monster exp bonusrate]` 与 `[clear exp bonusrate]` 由 1.0 改为 2.0。备份 `Script.pvf.bak-20261123-step5`。**后续修正**：击杀经验主路径是 `[dungeon difficulty exp bonusrate]`，上述两个字段并非击杀经验主倍率；见 2026-11-24 经验/掉落修正。
- **2026-11-23（血量实测）**：frida 临时钩子实测悬空城：`diff=2`、怪物等级 26，HP `3068 → 38350`（12.5 倍基础；该列原系数 2.5，实际为原来的 5 倍）。当时误判为“85 级角色打低级图”，后续查库确认角色最高 28 级；真正原因是客户端 PVF 未同步：服务端 HP 只用于校验/经验，怪物死亡由客户端上报。更换客户端 PVF 后血量生效。诊断钩子已移除。
- **2026-11-24（血量/掉落再 ×10）**：血量在当前 5 倍基础上再 ×10，三张表第 5 行改为 `[50,100,125,250,250]`（相对原始 50 倍）；`etc/serverparameter.etc` 的 `[dungeon difficulty drop bonusrate]` 当时由 `[1.0,1.2,1.4,1.6,1.8]` 改为 `[10,12,14,16,18]`。悬空城 diff=2 实际 HP 约 `3068×125=383500`。备份 `Script.pvf.bak-20261124-step6`。**后续修正**：普通掉落主倍率改由全局 `SetItemDropRate(10)` 控制，该难度字段已恢复为相对值。
- **2026-11-24（血量根因）**：服务端 `CParty::kill_monster` 对客户端上报伤害与 `getHpMax()` 只做 hack 计数，不拒绝死亡；怪物实际死亡/血量由客户端本地 PVF 决定。因此只改服务端 PVF 无法让怪物变硬，需客户端同步 `Script.pvf`（或改客户端表）。已通过 GM 静态目录提供当前打过血量/掉落补丁的 PVF 供客户端替换测试。
- **2026-11-24（经验/掉落修正）**：反汇编确认怪物击杀 EXP 实际使用 `[dungeon difficulty exp bonusrate]`，已由 `[1,1.7,2,2.8,2.23]` 改为 `[2,3.4,4,5.6,4.46]`；全局 `[monster exp bonusrate]`/`[clear exp bonusrate]` 保持 2.0。普通掉落主倍率由 frida 在启动时调用 `CDataManager::SetItemDropRate(10.0)`（两个频道运行时 `dropRate=10`），并把 `[dungeon difficulty drop bonusrate]` 恢复为 `[1,1.2,1.4,1.6,1.8]`，避免和全局 10 倍重复叠乘。备份 `Script.pvf.bak-20261124-step7`、`frida.js.bak-20261124-before-drop10`。
- **2026-11-24（HP /5、EXP 再翻倍、客户端 v2）**：三张 HP 表由 `[50,100,125,250,250]` 改为 `[10,20,25,50,50]`；`[dungeon difficulty exp bonusrate]` 再 ×2 为 `[4,6.8,8,11.2,8.92]`，`clear`/`monster` exp 改为 4.0，`clear rank` ×2；全局 dropRate 仍为 10。生成并发布客户端 `Client_Script_20261124_v2.pvf`，包含全部既有 PVF 改动；旧 HP50 文件移除。备份 `Script.pvf.bak-20261124-step8`。
- **2026-11-24（客户端 PVF 登录校验）**：新增服务端 guard（5505，校验 SHA-256 + HMAC + 时间戳）和客户端 `dnf-pvf-guard.exe`；容器 gate 改为宿主机 `127.0.0.1:5506`，外部 5505 只走 guard。无签名/旧 PVF 请求 403；正确签名请求已能转发到 gate。服务 `dnf-pvf-guard.service` 已启用。客户端仍需安装 guard 并用它启动登录。
- **2026-11-24（guard 自动更新 PVF）**：服务端 guard 增加 `/pvf/manifest.json` 与 `/pvf/Script.pvf`，下载副本为 `pvf-guard/client/Script.pvf`；新增 `sync_client_pvf.sh` 同步副本/哈希并重启 guard。客户端 guard 启动时比对 manifest，发现旧 PVF 自动下载、SHA-256 校验、备份 `Script.pvf.bak-pvfguard`、原子替换并启动登录器；已用旧 PVF 实测更新成功。
- **2026-11-24（NPC 装备进深渊池）**：确认真正控制随机池的是装备 `.equ` 的 `[creation rate]` 与 `boss drop` 分类；给 40 件 NPC/APC 装备补 `[creation rate] 500`，三件 boss drop 装备移除分类。因文件长度变化完整重排 PVF 数据区，全量校验 343,377 个 CRC 通过，服务端 `Loading Items Success`、频道正常。新 PVF 已同步 guard 下载副本/期望哈希；静态包 `Client_Script_20261124_npcabyss.pvf`。备份 `Script.pvf.bak-20261124-step9`。
- **2026-11-24（50级直达券）**：复用 stackable 7912，改造成账号绑定的 `50级直达券`；新增 frida 双路径使用钩子，使用后走正常经验升级到 50 级。**19:30 改版**：不再走 `gm_quest_queue`，改为直接标记 1~49 级 351 个主线完成，并只对未完成任务补发 QP（合计 1658）；旧队列 id4 已取消。GM 已向 `free` 发送新版测试券；实测日志显示 marked=297/skipped=54/qp+1384。另发现 `free` 存档原有 66~69 四个 50 级任务标记；又因初版未按职业过滤，多标了 67 个其他职业 1~49 任务（QP 248）和 50 级 QP 26。已清除这些标记，并把 `free` 的 QP 从 624 调到 350；现只保留 job4 可完成的 284 个 1~49 任务（及原有 1 级任务 1016）。备份 `Script.pvf.bak-20261124-step10-level50ticket`、`frida.js.bak-20261124-before-level50ticket`、`frida.js.bak-20261124-before-directquest`。
- **2026-11-24（GM ZeroTier 状态）**：GM 面板新增 `/api/zerotier`，通过固定参数调用 `sudo -n zerotier-cli` 获取本机 info、网络列表和 peers；页面显示 LEAF 用户/控制器节点、DIRECT/RELAY、延迟、路径、最近收包时间，10 秒自动刷新。已实测接口返回本机节点、网络 `dnf` 与 ZT IP（均已脱敏）；当前仅有控制器 LEAF，无用户节点在线。
- **2026-11-24（GM 在线状态）**：frida 增加 `frida.online_users` 表，登录/下线钩子实时写入，TimerDispatcher 每 10 秒心跳校正当前频道在线列表；GM `/api/search` 返回账号/角色 `online` 字段，新增 `/api/online`，搜索页显示在线/离线徽标并每 5 秒刷新。已实测 `Rain` 在线、`free` 离线。
- **2026-11-24（经验 4→15）**：`[dungeon difficulty exp bonusrate]` 由 `[4,6.8,8,11.2,8.92]` 改为 `[15,25.5,30,42,33.45]`（相对初始 15 倍）；`[clear exp bonusrate]` 和 `[monster exp bonusrate]` 由 4.0 改为 15.0；`[clear rank exp bonusrate]` 保持不变。因字段长度不变，原位修补；全量 343,377 文件 CRC 通过，两频道 `Loading Items Success`。新 PVF SHA-256 `1b3eb484...`，已同步 guard；备份 `Script.pvf.bak-20261124-step11-exp15`。
- **2026-11-25（60级直升券 + 普通任务）**：新增 stackable 8331 `60级直升券`；frida 支持 7912/8331 双券并移除 EXP_DIAG、旧 50 券队列 loader。任务数据改为 epic + 常规 `[common unique]` 普通任务（排除 `job/`、`Event/`、`twdf/`、`Expertjob/`），普通任务不增加 QP。job4：50 券 367 个/QP1410，60 券 522 个/QP2106。新 PVF SHA-256 `f89c10e7...`，大小 `184,480,716`；全量 CRC/header/tree 通过，两频道启动成功，guard 已同步。已给 `free` 邮寄 1 张 8331 测试券。备份 `Script.pvf.bak-20261125-before-60deploy`、`frida.js.bak-20261125-before-cleanup60`。
- **2026-11-25（装备卖价）**：反汇编确认 `Store::GetSellItemPrice` 使用 `[value] × [percent] / 1000`，装备再按耐久比例；`CEquipItem::IsRandomOption()` 为随机属性装备分支。将所有 27,225 个有 `[value]` 的装备模板 ×10，`[percent]` 第三项 `30→1000`（随机属性 100%），第一项保持 200（普通 20%）。新 PVF SHA-256 `2411523e...`，全量 CRC 通过、两频道启动成功、guard 已同步。普通装备最终卖价约 ×10，随机属性装备约 ×333。备份 `Script.pvf.bak-20261125-before-value10-live`。
- **2026-11-26（材料 ×100 + 远古 Boss 额外装备）**：frida 新增击杀上下文/材料数量/Boss 额外掉落钩子。50 级以上击杀时，`[material]` 数量改为 100；远古 Boss 通过 `CParty::drop_item_gm` 直接地图掉落额外装备。机械牛及其他 Boss 按击杀者职业随机泰拉石武器；虫王三首饰（20133/22128/24137）各 10%。未改 PVF；frida 两频道加载 `drop enhancement hooks installed`，两频道启动成功。备份 `frida.js.bak-20261126-before-material-bossdrops`。
- **2026-11-26（硬币 10~100 + 领主券掉落）**：同桌硬币 8388 原为世界掉落（41%、数量 1），frida 增加无击杀上下文的 add_info 钩子改为随机 10~100；远古/魂·远古/异界 18 个领主各 10% 随机掉 6 种券（8267/8237/8324/8380/7814/8378）。未改 PVF，两频道重启后 frida 加载正常。备份 `frida.js.bak-20261126-before-ticket-bossdrops`。
- **2026-11-26（材料改为 1~20 倍）**：材料钩子由“固定随机 10~100 个”改为“原数量 × 随机 1~20”，并新增 `CUser::CheckQuestMonster`（0x0866CB04）场景标志 `drop_enhance_in_quest`，任务材料收集也按倍率；结果不超过物品堆叠上限。另修复 `CParty::kill_monster` 怪物 ID 取错参数（应为 `args[2]` 而非 `args[3]`），此前远古/Boss 掉落增强整体未生效。备份 `frida.js.bak-20261126-before-mult120`、`frida.js.bak-20261126-before-argfix`。
- **2026-11-26（修复：分解/掉落只显示不落库）**：分解 ×10 挂在 `get_disjoint_result_`（仅预测用）上无效，改钩实际链路 `DisJoint::GetResult`；材料 10~100 的 `set_add_info` 钩子原本对所有写入生效，会把分解产出覆盖成 10~100，改为仅击杀/世界掉落（新增 `CWorldDrop::generateRandomItem` 标志）生效；直升券钩子把 `increase_status/use_stackable` 的槽位误当 item id，导致用券不消失，已修正按槽位取 itemKey。已实测分解与材料掉落正常。备份 `frida.js.bak-20261126-before-disjoint-getresult`、`-before-slotfix`、`-before-gatefix`。
- **2026-11-26（70级直升券）**：复用 stackable 8267 改造为 `70级直升券`（1~84、堆叠 1、`[expUp] 100` 占位），frida 支持 7912/8331/8267 三券；新增 `quests_1_69_qp_job{N}.txt`（job4 691 个/QP2930）。因 stringtable 结构限制放弃新增 8347。新 PVF SHA-256 `303a2da5...`，全量 CRC 0 错误，两频道启动成功，guard/GM 已同步。备份 `Script.pvf.bak-20261126-before-70ticket`、`frida.js.bak-20261126-before-70ticket`。
- **2026-11-26（四职业分解/提取 ×10）**：frida 新增 `hook_profession_yield_10x`。分解师 `CDisjointer::get_disjoint_result_` 主产物/附加/大成功数量 ×10；炼金术士、人偶师、附魔师的 `get_extraction_count` 返回值 ×10。不改大成功率和 PVF；待实测四种职业实际产出。备份 `frida.js.bak-20261126-before-profession-yield10`。
- **2026-11-27（Boss 额外池 + 深渊史诗 + 血量 + 券槽位/难度）**：移除 Boss 额外池的 `checkBossRoom` 门槛（远古/魂/异界 boss 房常不是地图终点），补全魂·悲鸣 61756、魂·卡勒特 61136、异界哥布林王国 61809、兰蒂卢斯鹰犬 61416，并把 1084/1085/61001/61278/61614/61628 加入远古泰拉石池；`itemdropinfo_monster_hell.etc` 两组史诗区间各 ×10（3.5%→35%、0.15%→1.5%），神器区间保持不变；三张 `monsterapcdifficultybonus.tbl` 血量行减半为 5/10/12.5/25/25；70 券使用后解锁辅助装备/魔法石槽并刷新客户端；frida 登录时把 333 个副本难度解锁到 5 并同步 `member_dungeon`。新 PVF `ab78bae0...`，全量 CRC 通过，两频道启动成功，guard 已同步。备份 `Script.pvf.bak-20261127-before-hp50-epic10`、`frida.js.bak-20261127-before-bossfix-diffunlock`。
- **2026-11-27（普通图粉装 30% + 赛丽亚商店）**：三张普通掉落/可破坏物稀有度表把粉装由 1% 调到 30%、紫装由 55% 调到 26%；`itemshop/equipmentshop7.shp` 增加 10 个强力人偶（100w/个）、奶爸人偶 8351（100w）、深渊邀请函/挑战书（5w）、斗神之吼/霸体/精神刺激药水（5w/个），价格写入对应 `.stk` 的 `[price]`。PVF 完整重排，大小 `184,480,984`，SHA-256 `afd7c489...`，全量 CRC 通过，两频道启动成功，guard 已同步。备份 `Script.pvf.bak-20261127-before-pink30`、`Script.pvf.bak-20261127-before-seria-shop`。
- **2026-11-27（领主额外池 SP+20 + 难度爆率）**：远古/魂·远古/异界领主额外池加入 SP+20 技能书 `1038`（独立爆率），TP+1 `1204` 保持独立；额外池爆率按难度 1~5 调为 10%/12.5%/15%/17.5%/17.5%（最高档封顶）。约定以后新增额外池物品默认独立爆率，除非明确要求放入共享随机池。
- **2026-11-27（Rain SP 恢复）**：Rain（charac_no=3）`remain_sp` 由 `2147478778` 恢复为异常前最后正常值 `255`，`remain_sp_2nd` 由 `2147483647` 恢复为 `3450`；技能加点 `skill_slot` 未改。依据 MySQL binlog：2026-11-25 11:40:59 前为 255/3450，之后同时跳变为接近 INT_MAX 的异常值。
- **2026-11-27（仓库归档 guard）**：把 `dnf-gate-guard` 的客户端/服务端源码、`build.sh`、systemd unit、`sync_client_pvf.sh` 归档到仓库 `guard/`；公开版本移除硬编码 HMAC 密钥和 ZeroTier 虚拟 IP，密钥改为构建时注入；`hmac_secret`、`client/Script.pvf`、编译产物不提交。
- **2026-11-27（取消分解额外 ×10）**：`hook_profession_yield_10x` 移除分解师 `DisJoint::GetResult` 与预览诊断钩子，避免和全局倍率收益双重叠加；炼金/人偶/附魔提取 ×10 保留。frida 日志改为 `profession extraction x10 hooks installed (decomposition extra disabled)`。
- **2026-11-27（Boss ID/泰拉石/70 券/槽位修复）**：`CParty::kill_monster` 的 `args[2]` 实为地图 UID，改钩 `CBattle_Field::kill_monster` 并在 `onLeave` 读 `map_monster+0xc`；实测狄瑞吉 `62116` 掉防具。泰拉石改为只认牛头械王 `17`，删除 `ANCIENT_MONSTER_IDS` 泛匹配。70 券改为 `increase_status` onLeave 同步生效并主动删物品，`use_stackable` 不重复删。槽位字段纠正为 `charac_stat.add_slot_flag`，GSDF/Rain=3。备份 `frida.js.bak-20261127-before-bossid-ticket-slot`。
- **2026-11-27（血量恢复原始）**：三张 `monsterapcdifficultybonus.tbl` 的 HP 行由 `5/10/12.5/25/25` 恢复为干净 PVF 的 `1/2/2.5/5/5`；等长原位替换，重算 CRC；新 PVF SHA-256 `a430e5af...`，guard 已同步。备份 `Script.pvf.bak-20261127-before-hp-original`。
- **2026-11-28（三档概率 + 新独立池）**：远古基础 10/12.5/15/17.5/17.5%，异界 +5、魂图 +10 个百分点；主额外池加入硬币 `8388×100`、纯净的增幅书 `1286`、优质便携式分解机 `2600548×20`；新增附魔宝珠 26 件、灿烂徽章 16 件、三国名将礼盒 `[10008769,10008770]` 三个独立池；三国两礼盒合并为一个池一次判定，`10008770` 从主池移除；数量 >1 用 `drop_item` 钩子改为地面堆叠。未改 PVF。（2026-11-30 后续：删除三国礼盒，宝珠/徽章改为每次随机 3 件、分别掉落。）
- **2026-11-28（赛丽亚商店第二批）**：`itemshop/equipmentshop7.shp` 新增鹰眼药剂 `2600019`、燃烧瓶 `6005`、爆弹 `6012`、神秘世界的玩具 `2600257`、天空树果实 `6004`、狂龙之吼 `1025`、睡眠贝肉 `1061`、火蜥蜴药水 `1017`、雪杰克药水 `1018`、暗黑倾向药剂 `1082`、邪恶药剂 `1072`，统一 50,000；价格写入对应 `.stk` 的 `[price]`。PVF 完整重排，大小 `184,481,056`，SHA-256 `8d09572e...`，全量 CRC 0 错误，两频道启动成功，guard 已同步。备份 `Script.pvf.bak-20261128-before-seria-shop2`。
- **2026-11-28（赛丽亚商店第三批：50 级传承）**：上架神圣的战争女神防具 25 件、神圣的斗魔命运首饰 3 件、50 级普通传承武器 28 件，统一 1,000,000；价格写入 `.equ` `[price]`，商店 `.shp` 增加 56 个 ID。PVF 完整重排，大小 `184,481,336`，SHA-256 `8ec0b3e4...`，57 个文件内容变化，全量 CRC 0 错误，两频道启动成功，guard 已同步。备份 `Script.pvf.bak-20261128-before-seria-shop3`。
- **2026-11-30（70 券 SP/消耗 + 独立掉落 + 分散）**：`api_CUser_gain_exp_sp` 清零 SP/SFP 输出参数，修复 70 券使用后 SP 变成 `0x01000000+`；删除券后补 `CUser::SendUpdateItem` + `CUser::SaveInventory`，解决客户端不消失/重登复活；`TICKET_BOSS_DROPS` 改为 6 件逐件独立；`CParty::drop_item_gm` 通知坐标 300/240 随机偏移 ±80，解决多件掉落重叠。数据库修复 charac_no=4 为 `7680/7680`、Rain 为 `255/3450`。frida 语法通过、两频道加载正常。备份 `frida.js.bak-20261130-before-ticket-sp-independent`、`skill_bak_20261130_before_spfix.sql`。
- **2026-11-30（宝珠/徽章随机 3 件，删除三国礼盒）**：`ENCHANT_BEAD_DROPS` / `TOP_EMBLEM_DROPS` 命中后用 `pick_random_unique(pool, 3)` 取 3 件不同物品，逐件掉落，每件 1 个；删除 `SANGUO_BOX_DROPS` 与 `sanguo box drop` 判定，三国名将礼盒不再掉落。frida 语法通过，两频道热加载正常。
- **2026-11-30（异界礼盒 + 材料/分解 10x）**：新增异界 Boss 三种勇者礼盒（`8382/8383/8670/8671`，随机 1 种，`rd.rate` 15%~22.5%）；新增 `OTHERVERSE_MATERIAL_IDS`，异次元碎片/恶魔结晶/异界记忆碎片等固定 ×10；新增 `otherverse_equipment_ids.txt`（7,710 件）与 `DisJoint::GetResult` / `CDisjointer::get_disjoint_result_` 钩子，分解异界装备结果 ×10。frida 语法通过，两频道热加载 `equipment_ids=7710`。备份 `frida.js.bak-20261130-before-otherverse-box-material10x`。
- **2026-12-01（镇魂图 10x + 时空之门修复）**：魂图 Boss 额外池新增 `镇魂之石 10000204 ×10` 惊喜掉落，概率沿用 `rd.rate`（20%~27.5%）；从 `ANCIENT_BOSS_IDS` 移除 TimeGate/OldScreamingCave 的 `61614/61628`，并新增 `CBattle_Field::get_dungeon_index` 过滤，时空之门普通副本 `70~77/515/518/10001/10002` 不再触发 Boss 额外池。frida 语法通过，两频道热加载正常。备份 `frida.js.bak-20261201-before-soul-surprise-timegate`。