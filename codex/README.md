# SideRead for Codex

在仓库根目录执行 `./scripts/check`，再执行 `./scripts/install-codex`。安装器需要 Go、Python 3 与 Codex CLI。它会生成一个本地插件市场，编译嵌入阅读界面的 Go 程序，并向 Codex 注册 `sideread@sideread-local`。安装器用 `codex mcp get sideread` 核对启动路径、启用状态和插件版本。卸载用 `codex plugin remove sideread@sideread-local`。本地笔记保留在 `$XDG_DATA_HOME/codex-sideread`，默认是 `~/.local/share/codex-sideread`，与 Antigravity 分开。

## 已有对话中启用或升级

桌面端可能保留当前对话的旧服务连接或旧面板。若点击引文打开普通网页、出现 “Couldn’t display SideRead” 或仍显示旧界面，请先保存笔记，关闭旧的 SideRead 标签和失败的引文网页。在 Settings → Plugins 中关闭再启用 SideRead，等插件列表刷新后回到原对话，重新点击原来的引文。无需复制对话或重建索引。若主机仍未加载插件，可按 [OpenAI 本地插件说明](https://developers.openai.com/plugins/build/plugins) 重启桌面端。

可通过原版页按钮的提示“按 PDF 字符坐标选文”确认当前页已加载字符坐标。安装器只能检查 CLI 注册，无法替运行中的桌面端重载插件或授权链接。

## 查原文

1. 在对话的面板菜单选择 SideRead，或让 Codex “打开 SideRead 书架”。在书架搜索书名，选择对应 PDF。没有 Zotero 时仍可用本地 PDF 或 Markdown。
2. 选择放大镜，输入问题，按“查原文”。混合检索只在提交时请求语义服务。手动切到“全书查词”或“本页”可离线逐字搜索。混合检索只返回原文候选，相关性和署名需要对照原书判断。
3. 点原文跳转，短暂高亮不会创建笔记。原版页可以直接选文，点击“笔记”保存摘录和感想，点“复制”即可粘回对话。缺少可信行坐标的段落会停用原版划选，此时可切到流式重排选文。点击书架返回按钮可另开一本书，点击书名标签切回。侧栏在当前实例记住近期搜索，卡片与阅读进度保存在本机。
4. 在对话中通过 `sideread_reference` 为已核对的段落生成本机链接。已授权的桌面端可经 [OpenAI 深度链接及标签复用协议](https://github.com/openai/mcp-extensions/blob/main/docs/spec.md#deep-link-entrypoint) 将同书的后续链接交给已有标签。若未接管链接，可将链接粘贴进书架搜索框。链接使用保留域名，不提供公网网页。换设备或换版本需重新核对。插件不发送聊天消息或代写感想。

## 模块边界

- 目录 `codex/` 负责 [Codex 插件](https://developers.openai.com/plugins/build/plugins) 的启动、技能和查询进程配置。原 Antigravity 入口与本地查词不调用外部服务。
- `internal/discovery` 按出版物和问题获取候选，维护短期分页。超过 10 分钟或缓存被淘汰后，需重新提交。外部命令由 `SIDEREAD_PASSAGES` 指定，默认的 `query` 适配本机的 `zfulltext passages`，其契约见 [research-infra](https://github.com/semantic-craft/research-infra/tree/main/tools/zotero-vector)。命令以 JSON 返回匹配页、正文、命中通道和关键词。配置程序不应依赖宿主或调用阅读器。
- 默认语义查询通过 `with-secrets` 给该次 `zfulltext` 进程注入 Gemini 凭据，仅向嵌入服务发送问题。索引创建、更新、设备同步、模型配置由外部工具管理。阅读器不读写向量库，不发送标注、感想或 PDF。未安装适配工具、缺少凭据或没有可核对的版本时，界面显示回退状态。
- `internal/passage` 在正在阅读的 PDF 上核对文本、书签和篇首署名。无法核实的字段留空，前端显示待核。仅支持带可靠物理页定位的 PDF 版本进行混合检索。卡片可以独立复制。Glaux Reader 和 Zotero Bridge 均无需启动。
