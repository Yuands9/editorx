# EditorX 测试用例

自动化测试使用生成的样例和本地服务。手工验证时使用独立的 EXE 和 `VIVA_EDITOR_DATA_DIR`，样例、日志及 WebView2 用户数据放在项目的 `.dev` 下。早期记录中的 `.dev` 路径指当次验证产物，已清理的试用包或临时文件可用下列命令重新生成。现行发布证据以当次清单为准。

## 当前工作树专项回归

当前开发树位于 `D:\codexProjects\editorx`。发布基线和最近一次用户验收见 [开发交接](handoff.md)。每个功能完成后按 [Windows x64 测试包](design.md#windows-x64-测试包) 交付，并在隔离目录验证安装和启动。

| 场景 | 步骤与验收 | 自动化入口 |
| --- | --- | --- |
| 稳定原文与外部修改 | 打开超过 64 MiB 的 UTF-8 纯文本，进入完整编辑并连续保存两次，确认撤销和后续编辑可用。用另一个进程替换原文件，确认陈旧的校验结果失效并进入保存冲突流程。 | `TestLargeUTF8StableSourceSaveAndContinueEditing`、`TestLargeUTF8IgnoresPreparedVerificationAfterSourceChanges` |
| 索引进行中进入编辑 | 在行索引仍在运行时进入完整编辑，确认完成后能正常进入。在包含无效 UTF-8 的样例中，分页浏览的行索引仍可使用。 | `TestLargeEditWaitsForRunningUTF8Index`、`TestLargeUTF8BrowseIndexSurvivesTextValidationError` |
| 日志追加与轮转 | 跟随 UTF-8 日志，在外部追加数行，再截断或替换文件。确认追加后全局行号连续，轮转后显示新文件的行号和内容。 | `TestLargeLogFollowExtendsIndexAndHandlesRotation` |
| 大文件反向查找 | 对重复文本执行前后查找，编辑一处命中后继续搜索，确认使用当前修订和选区中的结果。 | `TestLargeEditReverseSearchReusesBoundedMatches` |
| Markdown 图片和表格 | 在已保存 Markdown 中粘贴图片并预览，替换链接后检查状态刷新。在表格中用中文输入法编辑，检查键盘导航和撤销。 | `TestMarkdownClipboardImageAndLocalPreview`、`TestMarkdownPolishImageStatusFollowsTheCurrentSource`、`TestMarkdownRenderedTableCellIMEAndUndo`、`TestMarkdownPolishCellNavigationAndPDFOptions` |
| Markdown 图表和导出 | 使用含标题、Mermaid、表格、代码块和本地图片的样例。检查大纲搜索与代码块复制，导出 HTML、PDF、DOCX 后打开结果，核对图片、中文、链接和页面选项。尝试导出到同一源文件，确认没有覆盖。 | `TestMarkdownMermaidAndExportMenu`、`TestMarkdownPolishExportReferences`、`TestMarkdownPolishCopyAndOutlineSearch` |
| 面板和模式切换 | 在编辑器和 IDE 中最大化并还原面板，核对原编辑文档和面板状态。关闭另一种模式的入口后检查顶栏按钮，从设置重新开启。 | `TestWorkbenchPanelMaximizeAndRestore`、`TestCompanionModeSettingsControlLaunchEntrypoints` |
| 文件格式识别 | 分别粘贴含网址的时分秒 Java 日志、单独网址、`[主页](https://example.test)` 和 JSON，第三项先提示，确认后才显示 Markdown，其余依次为日志、纯文本和 JSON。手输标题和 JSON、输入法上屏、撤销及拒绝提示后均保持纯文本。直接打开含 Markdown 形状注释的已知脚本，再粘贴同样的无 shebang 内容到新标签，确认打开保留脚本的原格式、粘贴保持纯文本。 | `TestUnsavedDetectionKeepsEditingAndUndo`、`TestUntitledMarkdownPasteCanStayPlain`、`TestUntitledPasteFormat`、`TestScriptFileAndClipboardFormats` |
| 查找已打开文件 | 104 个同名标签，按分组和未保存条件筛选，按 Enter 定位折叠组内标签。 | `TestOpenTabsSearchThroughUI` |
| Windows 单次授权保存 | 用隔离普通文件核对替换成功、目标变化及内容校验失败。模拟授权期间重复保存、取消及外部修改，确认不覆盖冲突内容。手工验收时使用专用受限测试目录，分别取消 UAC、取消路径确认和确认保存，检查草稿与原文件。 | `TestApprovedSaveOnlyReplacesMatchingFile`、`TestAdminSaveConsentAndConflict` |
| 大型堆转储与二进制回退 | 打开超过 2 GiB 的有效 HPROF 和一个普通二进制文件。确认有字节视图和文件大小，可跳转到超过 2 GiB 的偏移、翻页及恢复会话。HPROF 另显示头信息，原文件不变。 | `TestJavaHeapDumpOpensInBinaryPreview`、`TestBinaryFallbackAndSessionPage`、`TestLegacyHeapDumpTabRestoresBinaryPreview` |
| draw.io 按需打开 | 用隔离配置打开 `.drawio`，完成首次组件准备并修改一个节点，保存后断网打开同内容的 `.dio`。确认修改存在，已有组件复用，取消首次下载后可重试。 | `TestDrawioOpensEditsSavesAndRestoresDrafts`、`TestDrawioComponentDownloadsAndReopensOffline`、`TestNativeDrawioOfflineEditor` |
| Open VSX 兼容性和分页 | 用包含多页结果的查询检查首屏、翻页、详情和返回列表。分别查看可导入片段的扩展及自定义编辑器扩展，检查详情解释、按钮状态和安装后的可用功能。 | `TestPluginCenterOpenVSXCompatibilityGate`、`TestOpenVSXPreflightChecksExtensionActivation`、`TestPluginCenterImportsOpenVSXResources` |
| Theia 与 Python 按需运行环境 | 在含 Theia 清单的 Windows x64 安装包中首次打开工作台，再断网重开并运行已安装的本地插件。Python 用缺少 Node.js 的隔离环境执行定义跳转并完成组件下载，断网重试跳转和引用；损坏包应拒绝安装，恢复后可以重试。 | `TestTheiaWorkbenchRejectsCorruptPackageAndReusesInstall`、`TestPythonNodeInstallVerifiesAndReusesArchive` |

在当前工作树执行以下 Windows 专项命令。手工用例使用临时文件和隔离的数据目录。

```powershell
. .\tools\dev-env.ps1
$go = Initialize-VivaDevEnvironment $PWD.Path
$cases = '^(TestLargeUTF8.*|TestLargeEditWaitsForRunningUTF8Index|TestLargeEditReverseSearchReusesBoundedMatches|TestLargeLogFollowExtendsIndexAndHandlesRotation|TestMarkdown(ClipboardImageAndLocalPreview|RenderedTableCellIMEAndUndo|MermaidAndExportMenu|Polish.*)|TestWorkbenchPanelMaximizeAndRestore|TestCompanionModeSettingsControlLaunchEntrypoints)$'
& $go test -mod=vendor -tags editorx_public -count=1 -timeout 6m -v ./internal/editor -run $cases
```

### Markdown 图片与资源专项回归

- `TestMarkdownSaveAsCopiesLocalImages` 检查跨目录另存的取消、引用式和 HTML 图片去重、原图与副本内容。`TestMarkdownSaveAsPreservesConflictingAssets` 覆盖同名异内容的预检。
- `TestSearchResultsPauseWhenCollapsed` 验证收起暂停和展开追平。`TestRecentSameNameFindAndOpenByKeyboard` 验证窄窗口同名文件可区分且可键盘打开。`TestTabManagerPreservesCurrentDirtyAndPinnedTabs` 验证按最近活动排序及批量关闭边界。
- `TestRecoveryCleanupIsolatesDamagedReceipt` 覆盖按来源保留可疑快照、正常清理及原样导出。`TestSessionDefersCleanBackgroundTextWithoutLosingFallback` 验证延迟正文在另一次保存后仍可恢复。`TestNamedWorkspaceRetainsLayoutWithoutDuplicatingDrafts` 和 `TestSessionSkippedLaunchIsolatedFromPriorDrafts` 核对工作区和独立启动不覆盖原草稿。
- `TestTabManagerMovesOnlyCheckedVisibleTabs` 验证勾选后切换筛选、按范围移动分组。`TestWorkspaceManagerKeepsIdentityAndActualSplit` 验证重命名、更新、缺失路径和普通双文件分屏。`TestNativeNamedWorkspaceWindow` 检查隔离桌面中的工作区窗口复用及原草稿保留。`TestRecoveryCenterFiltersAndExportsWithoutOverwritingOriginal` 核对草稿分类和正文保护。
- `TestRecoveryExportsCompleteThroughFileDialog` 验证从恢复中心菜单完成正文与 ZIP 导出。`TestRecoveryExportsProtectOriginalAndRecoveryDirectory` 检查原文件、硬链接、恢复目录链接和损坏索引的原路径保护。`TestRecoveryCenterSeparatesCorruptCompressedDrafts` 验证压缩格式、长度和摘要错误归入异常，以及 ZIP 保留损坏的原始字节。
- `TestTabManagerReconfirmsWhenCloseScopeChanges` 验证清空搜索或标签改为未保存时撤销旧确认，重新确认后按新范围关闭。

- 在预览和分屏源码粘贴截图，核对路径提示及目录入口。更改位置到带空格的目录，检查引用、文件内容和一次撤销。预览中右键图片可再次打开位置操作。
- `TestMarkdownImageNoticeTracksEditsInColumn` 覆盖分栏、同一图片多次出现、在图片前插入中文和撤销。`TestMarkdownImageAuditLocalURLs` 检查网址参数、片段、编码路径、文件地址、HTML 链接和 `srcset`。
- 移除正文引用只修改文档。`TestMarkdownImageRecycleRechecksSavedReferences` 在确认时重查磁盘版本和打开草稿，保留仍被引用或等待确认时被替换的文件。用隔离图片和 `EDITORX_TEST_IMAGE_RECYCLE=1` 验证 Windows 实际回收。
- `TestSessionLayoutWritesWithoutRewritingDraft` 检查光标和分栏变化只写布局文件，重启后恢复布局和草稿。过期、截断的布局文件不能影响新草稿。历史备份仍由完整会话更新。
- `TestEditorStorageComponentRemoval` 检查取消和确认移除组件时的文件与配置。`TestMarkdownBackgroundReclaimsImagesAndLayout` 检查后台释放和重新激活。`TestCodeEditorChangedLineMatchesFullLayout` 比对大文本增量排版和完整排版的偏移、行宽、折行及制表符。
- `TestLocalHistorySharedBudget` 验证不同文件共享容量，优先清理最旧版本。`TestSessionTextFilesBackupAndPurge` 验证原文件丢失、快照损坏回退及加密后清理。`TestMarkdownClosedPreviewNotRetained` 检查关闭后释放。`TestLargeTrackedMixedTextEdits` 覆盖中英文与表情的替换、撤销、重做。
- `TestSessionMissingIndexAndInterruptedSnapshot` 和 `TestSessionSharedBaseRecovery` 验证主索引丢失、正文快照损坏和恢复时原文件发生变化。只有原文件摘要一致时才允许用它恢复缺失的保存基线。
- `BenchmarkMarkdownSplitTyping` 和 `BenchmarkSessionPersistence` 使用与原版本相同的输入口径。另核对增量排版的表格、任务与链接位置。

### Markdown 预览空行

- `TestMarkdownPreviewGapPreservesMapping` 检查段落间插入空行、打开弹窗和完整重排后的任务位置。首次打开无标题文档应收起大纲，手动展开后保持位置。切换只读时额外空行仍在。
- `TestMarkdownPreviewExtendsBeforeEditingTail` 检查每次增加 2 万排版行时的滚动、光标及编辑边界。超过 12 万排版行时，检查大纲和搜索的“定位源码”指向目标。阅读锁定时保留锁定，不能通过跳转解锁。
- `TestMarkdownLongResultPages` 检查 10,005 处命中的双向跨页、循环开关和最后一处替换。`TestMarkdownLongLimitSelection` 检查未展示的单处匹配不能直接修改，跨格式定位能选中实际源码。
- `TestSessionOnlyDraftSurvivesLostBaseAndOlderBackup` 模拟唯一标签的基线损坏且原文件已变化，检查旧备份、二次重启、恢复副本导出与拒绝过期操作。`TestSessionPartialRecoveryRetainsHealthyLayout` 检查恢复提示只读以及其他标签的光标和侧栏宽度。
- `TestSearchPanelOffsetsSurviveAnotherQuery` 检查换词后再次双击原结果。`TestSearchResultsVirtualizationAndClosedTabs` 检查跨文件保留后续命中入口。`TestMarkdownReplaceStopsAtEndWithoutWrap` 检查末尾重复替换和向上查找。
- `TestSearchRegexpPagingMatchesStandardLibrary` 对照标准库验证锚点、零宽、大小写及捕获组替换。`TestMarkdownLongAppendSnapshotsAndUndo` 检查连续追加、正文中部插入和撤销后的旧快照。
- Windows 的 `TestMarkdownLongMiddleTyping` 在长文中间连续输入中英文和数字，核对原生光标、刷新前保存会话并恢复、撤销和中文输入法提交。性能对比时在 1.83 MiB 文档中段分别以 16 和 100 毫秒间隔插入 36 个汉字，区分是否打开查找，计入末次刷新。统计 Go 每字临时分配，不将其用作常驻内存。
- `TestSessionRecoverOnlyDamagedDraft` 覆盖主记录单独损坏、主备共用正文损坏、正常草稿保留最新内容及再次保存重开。`TestDocumentComponentOfflineFont` 检查离线字体正常读取、文件变更后拒绝错误内容。
- `TestMarkdownLongSearchReplaceAndUndo` 在分段加载边界两侧替换加粗及链接文字，检查网址、撤销和 F3。用 `TestMarkdownLongPositionAfterReclaimAndRestart` 核对跨标签和跨窗口尺寸恢复。用 `TestMarkdownSearchProjectionAndSplit` 核对增量分段后的查找文字与任务位置。
- `TestOpenTabsKeyboardAndLongDraft` 检查初始选择、上下键和长首行的编号。用 `TestSessionSmallDraftsStaySplitAcrossBudget` 核对接近 2 MiB 的草稿持续使用独立记录。用 `TestInstallationComponentInventory` 验证标准、轻量、旧安装无清单及待移除文件发生变化的情况。
- `TestMarkdownPolishImageStatusFollowsTheCurrentSource` 检查旧图释放、保留仍有引用的图片及磁盘原图。另用四张 1536 × 1024 本地图片填满缓存，换为第五张后应能加载。超额时滚动到新区域，点击“重新加载当前区域”。
- `TestSessionMediumDraftsRoundTrip` 检查中等大小的多标签草稿重新打开后内容一致。`TestUpdatePendingRetainsVerifiedPreviousPackage` 检查分批发布时重新核对上一个安装包，摘要变化时不再提供。

在预览和分屏的可编辑区域输入第一段，连续按三次 Enter 再写下一段。检查光标不回跳，两行额外空行仍在。按一次退格只删一行，可点进剩下的空行输入。验证文首、段首和 Shift+Enter，查看源码确认没有占位字符。对应 `TestMarkdownPreviewKeepsBlankRowsAfterTyping` 和 `TestMarkdownPreviewParagraphEnterAndBackspace`。

### Markdown 表格专项回归

使用文件 `表格验收.md`，在可编辑预览运行以下用例。先保存示例，为拖拽、撤销和重开提供相同的基线。

```markdown
开头段落。留意点击表格前后本段和表后文字的位置。

| 事项 | 状态 |
| :--- | ---: |
| A\|B | 待办 |
| 复核 | 完成 |

两表之间的正文。

| 第二张表 |
| --- |
| 样例 |

结尾段落。
```

| 用例 | 步骤和预期 |
| --- | --- |
| MT-01 插入与继续写作 | 在一段独立正文中打开「插入表格」，悬停 `3 × 3` 时显示含表头的尺寸。按 Esc 可取消并保留原文。分别插入 `3 × 3` 和 `1 × 1`，光标进入左上表头，可输入中文、增加行列。「表后继续」或 Ctrl+Enter 后的输入落在表后的独立段落。 |
| MT-02 单元格与整表 | 从正文移入表格，左上角出现六点按钮。单击单元格时显示行列位置，能用输入法编辑；点击六点按钮显示整表选中提示和工具栏。切换到第二张表后工具栏跟随第二张表，点击正文可退出表格选区。 |
| MT-03 浮动定位 | 比较点选前后相邻段落的位置，确认工具栏贴近表格且正文位置一致。把表格滚到预览顶部、滚出视口，再缩窄至约 480 像素，确认工具栏改位、隐藏和紧凑布局分别可用。 |
| MT-04 拖拽与撤销 | 拖动列分隔线，再拖动行分隔线，观察随拖动预览尺寸。松手后每次拖拽可分别撤销和重做，表格内容与邻接段落完全保留。在分屏观察拖动过程中源码到松手时才写入尺寸。 |
| MT-05 宽度与样式持久化 | 开启「自适应宽度」，再拖一列改变宽度；分别开关标题行、列，切换一组配色后保存并重开。检查选择的状态得到恢复。执行「恢复默认宽高」后只重置尺寸，保留配色和标题设置。增删行列后检查剩余尺寸随对应单元格移动。 |
| MT-06 粘贴与边界 | 从 Excel 复制两行、三列含 `A\|B` 的数据，从最右一列单元格粘贴。确认自动扩展所需行列、竖线仍在原单元格、Ctrl+Z 一次撤销整次粘贴。再试超出 24 列和 100 行的粘贴，确认有反馈且原文保留。 |
| MT-07 只读和导出 | 切到只读预览，确认可阅读，拖动、编辑入口不可用。导出 HTML 并打开，确认表内容、对齐及后文保留，HTML 文件中没有 `editorx:table` 内部注释。 |

```powershell
. .\tools\dev-env.ps1
$go = Initialize-VivaDevEnvironment $PWD.Path
$cases = '^TestMarkdown(Table|SmallTable|RenderedTableCell|LivePreviewTableNavigation|DefaultsToEditablePreview|PolishCellNavigation|MermaidAndExportMenu)'
& $go test -mod=vendor -tags editorx_public -count=1 -timeout 6m ./internal/editor -run $cases
```

表格专项覆盖 `TestMarkdownTableHoverHandleSelectsWholeTable`、`TestMarkdownTableResizeAndStyle`、`TestMarkdownTableLayoutTracksStructuralEdits`、`TestMarkdownTableGridQuickActionsAndPaste`、`TestMarkdownSmallTableCanGrowAndReturnToWriting` 等现有用例。Windows 安装后的真实鼠标拖动、窗口缩放和中文输入法用上表手工复测。

## 跨平台专项回归

| 场景 | 验收标准 | 自动化入口 |
| --- | --- | --- |
| Mac 磨砂与预览层序 | 在 0%、50%、100% 与深浅主题下检查 AppKit 窗口、原生按钮和预览命中。系统减少透明度时原生材质回退至实色。对照有无磨砂检查文档阅读面与独立侧栏透明设置。 | `TestNativeMacWindowBackdrop`、`TestFrostedPanelsKeepReadingSurfacesSolid` |
| HTML／HTM 分屏与预览 | 中文和空格路径下加载相对 CSS、JS、图片。检查实际画面，再检查未保存刷新、源文件字节和滚动恢复。切换标签、空闲回收后应可重新显示。Windows 原生用例使用隔离 WebView2 配置目录。 | `TestNativeMacHTMLPreview`、`TestNativeHTMLPreview` |
| PDF、XMind 与 Excel | PDF 首屏、大纲、翻页和缩放可用，XMind 保留显示位置，XLSX 编辑保存后可重新打开。打开设置覆盖预览时，原生内容不会盖住操作区域。 | `TestNativeDocumentOutline`、`TestNativeOfficeEditing`，Windows 另跑 `TestNativeDocumentComposition` |
| 项目搜索结果标签 | 使用文件掩码、正则和大小写条件打开结果。设置「在新标签中打开结果」，固定一页，再搜索一次。修改测试文件后在固定页点「重新搜索」，核对原条件、更新后的命中和固定状态。 | `TestIDEProjectContentResultTabs` |
| GitHub 下载失败 | 模拟 GitHub 返回 403，检查失败文件被清理、CNB 偏好立即保存，确认按钮才开始镜像下载，下一次直接使用 CNB。校验不符时不交付可执行文件。 | `TestUpdateOffersAndSavesCNBWhenGitHubDownloadIsBlocked`、`TestEditorCNBMirrorVerificationAndFallback` |
| AI 外部工具 | 用本地模拟服务测试 stdio 和 Streamable HTTP。核对设置保存、允许列表、两种确认结果、仅查看模式、服务异常和取消时关闭连接。 | `TestMCPConfig`、`TestMCPConfigurationAndApprovalDialog`、`TestMCPApprovalControlsAIExecution`、`TestMCPUnavailableServiceDoesNotBlockAnswer`、`internal/mcp` |
| TodoX 与 Java 项目切换 | 用新配置直接打开 TodoX，保留已有关闭偏好。切换两个 Java 项目并返回，确认复用索引且定位到活动项目。 | `TestTodoXDesktopPreferencesDefaultOnAndPreserveOptions`、`TestTodoXOpensFromSidebarByDefault`、`TestIDEJavaProjectSwitchReusesCurrentIndex` |
| 鼠标侧键 | 在编辑器和 IDE 中打开两份文本并跳转。点击后退和前进，核对光标、标签、分栏，以及弹窗开启时的处理。 | `TestMouseSideButtonsNavigateEditorHistory`、`TestNativeMouseSideButtonsNavigate`（Windows） |

### Mac 实机验收

1. 记录测试包标签、架构、macOS 版本和「减少透明度」当前状态。以 `VIVA_EDITOR_DATA_DIR` 指向独立目录启动测试包，保留应用日志和截图。Mac 构建及 Windows 原生入口分别见 [macOS 说明](macos.md)和 [Windows 原生检查](#windows-原生检查)。
2. 固定 EditorX 的位置和尺寸，令同一块蓝橙色背景位于窗口下方。普通编辑器和 IDE 都测试「磨砂玻璃」，在 0%、50%、100% 各截图。改变窗口背后的颜色，确认侧栏中部、工具栏、标题栏和状态栏的实际变化，检查正文对比度。补查深浅主题、失焦以及退出全屏后的状态。若系统开启了减少透明度，记录其回退结果。
3. 用相同样例在 0% 和 100% 分别打开 TXT、JSON、XML、YAML、CSV／TSV、Markdown、HTML／HTM、PNG／JPEG、PDF、XLSX 和 DOCX。按上表验证 HTML 实际画面，再连续在不同类型标签间往返 10 次，检查可见卡顿、闪烁和预览遮挡。记录 DOCX 的实际打开方式。系统渲染或视觉未检查的项目标为未测，另行记录证据路径。

## IDE 日常开发回归

| 场景 | 自动化入口与验收 |
| --- | --- |
| Java 跳转和索引 | `TestIDEJavaNavigationDoesNotWaitForCacheWrite` 暂停缓存写盘，在此期间执行 F12，必须定位到实现类。`TestIDEProjectHistoryAndTree` 另等异步缓存落盘。 |
| Vue／React 切标签 | `TestIDEFrontendChecksReuseCompletedTabs` 核对切回原版本复用诊断，未保存的依赖文件改动使诊断失效。`TestIDEFrontendLiveQuality` 使用项目的 TypeScript、ESLint 和 Prettier 执行实际诊断和格式化。 |
| Java / MyBatis 工具 | `TestIDEMyBatisMapperNavigation` 覆盖 Ctrl+T 到 XML、点链接回原位置、XML 语句 `id` 上 F12 到 Java。`TestIDEDeveloperShortcutsAndJavaRefactoring` 检查差异右栏的更新文本、跨文件修改和整批撤销。 |
| Spring Boot / Maven | `TestIDESpringRunConfigurationAndLaunch` 保存配置并用测试 Wrapper 核对启动模块、Profile、工作目录和两类参数。`TestIDEMavenFailedTestActions` 确认只显示本次的失败报告、跳到堆栈行，并重跑对应测试方法。 |
| 搜索与界面 | `TestIDEDirectorySearchPublishesBeforeScanFinishes` 在首批命中后取消，验证保留已显示结果。`TestIDEToolWindowsRetainStateAndEditorSpace` 和 `TestNativeIDEWindow` 覆盖停靠以及原生窗口生命周期。 |

在同一 Windows 机器、同一份 6,289 个 Java 文件的隔离样例上，对比 v0.47.0 源码与本轮。已建立索引、项目文件清单不变时，三轮基准的中位数为：单文件草稿变化刷新 8.77 ms → 0.27 ms，重复查询同一份草稿的刷新 1.56 ms → 1.92 µs。这组数据仅衡量 Go 索引刷新，窗口绘制、磁盘缓存写入和冷启动另行验证。

## 内置 TodoX 回归

在 EditorX 项目根目录运行。此组使用临时数据目录、本地 Git 仓库和测试服务。

```powershell
. .\tools\dev-env.ps1
$go = Initialize-VivaDevEnvironment $PWD.Path
& $go test -mod=vendor -tags editorx_public ./internal/editor ./internal/todox/... -run 'TodoX|Update|Stages' -count=1
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeTodoXBallPreview
```

| 场景 | 验收结果 | 自动化入口 |
| --- | --- | --- |
| 启用、关闭与隔离 | 新配置默认开启。已有显式关闭偏好继续生效，关闭后可从入口重新启用，浮球可独立关闭。恢复启用后悬停卡片能重现。旧共享数据只复制一次，独立版维护自己的任务。 | `TestTodoXSidebarEnablePrompt`、`TestTodoXMasterSwitchControlsPanelAndPreservesFloatingPreference`、`TestTodoXWorkbenchCopiesPreviouslySharedDataOnce`、`TestTodoXWorkbenchDoesNotCopyStandaloneOnlyData` |
| 列表、看板与回退 | 分类、来源、完成记录显示正确。调整排序后加急仍优先。自定义阶段出现在看板，阶段回退保留已勾选步骤。已完成任务可恢复到原阶段，阶段缺失时回到未开始。 | `TestTodoXWorkflowAndTaskSorting`、`TestTodoXTaskRollbackWhenStageIsUnavailable`、`TestStagesKeepReferencesThroughRenameAndReorder` |
| 编辑、排期与删除 | 编辑任务切换五个页签后统一保存。选择日期、点击增加小时和滚动分钟后按所选时间保存。删除须确认，取消保留任务。 | `TestTodoXDatePickerAndDeleteConfirmation` |
| 提醒和备份数 | 加减按钮和滚轮可改变数值。免打扰可设置跨午夜时段，关闭后清空。备份数保存后可重新读取，点击及滚轮变化限制在 1–99。 | `TestTodoXWorkflowAndTaskSorting` |
| 附件与 AI | 本地选择、文件拖入和粘贴图片都可添加附件。附件页显示缩略图，可打开原图。移除正在识别的图片会取消 AI 请求并保留草稿。 | `TestTodoXProjectCalendarAndAttachment`、`TestTodoXNewTaskClipboardAndDrop` |
| 备份与任务链接 | 独立版 ZIP 可互相导入，任务附件和链接可恢复。工作区中点任务的文件链接可回到关联行。 | `TestTodoXImportsAndExportsStandaloneZIP`、`TestTodoXLinkedTaskSurvivesBackupAndRestore`、`TestTodoXWorkbenchSidebarQuickEntryAndFileLink` |
| Windows 浮球 | 验证显示、关闭再打开、不抢前台、长标题下的操作按钮、更多菜单和关闭总开关后的资源回收。 | `TestTodoXPreviewActionsStayVisibleBesideLongTitle`、`TestNativeTodoXBallPreview` |

手工检查侧栏时，验证窄窗口能看到任务标题、状态和操作入口。滚动鼠标时，指向加减按钮可调整数值，移开后继续滚动设置页。用测试数据执行导入、删除和更新替换。

2026-11-30 的公开版专项回归同时覆盖 TodoX、更新、Java 快捷键与 Git 提交和推拉，结果见 `.dev/current-handoff/focused-public-final.log`。Java 用例在真实点击代码区后派发 `Ctrl+T`，并连续通过 6 次。Git 用例给各命令和后台操作独立的测试时限。

## 效率入口验收

新增回归：`TestLanguageCommentShortcut`、`TestActiveProjectContext`、`TestJSONPreviewEditPreservesSourceLayout`、`TestLargeJSONRightEditSaveUndoAndSession`、`TestProjectPreviewPreservesEditsAndReveal`、`TestProjectWatcherRefreshAndRelease`、`TestDirectoryReplacementPreservesDraftEncodingAndConflict`、`TestDirectorySearchUsesOpenBuffersAndRegexPreview`。

- 大 JSON：右侧修改后立即保存、未完成语法、撤销重做及会话快照；中文、字符串空格和转义符映射；旧后台结果不覆盖新输入。
- 项目：多根目录和嵌套根上下文、后台加载、展开恢复、定位文件、外部新增和修改刷新、稳定行 ID、移除后释放监听；预览切换保留草稿。
- 目录搜索与替换：非模态结果面板、跳转后保留结果、未保存缓冲命中、正则分组预览、逐文件勾选、编辑区替换一步撤销、UTF-16/BOM/CRLF 保留、外部修改冲突跳过。

2026-11-27 同机基准（Core Ultra 9 285H，3 次）：JSON 右侧单字符修改同步，3.8 MiB 从约 162 ms / 364 MB 分配降到约 27 ms / 13 MB；15.1 MiB 从约 640 ms / 1.46 GB 降到约 107 ms / 53 MB。这是同步函数耗时，不包含后续后台格式化和原生绘制，也不代表全部编辑位置。大文件首次同步仍有缓冲重建成本。

| 场景 | 预期 |
| --- | --- |
| 设置中切换五种预设，再逐项改绑、恢复默认、重启并切换另一窗口 | 绑定持久化并同步，无重复触发。原有自定义键优先于新默认键。Sublime Ctrl+D 选择匹配。IDEA Ctrl+S 全部保存 |
| Ctrl+P 输入中文、文件名缩写、路径片段；打开同名不同路径文件 | 标题和路径能区分；已打开标签优先且不重复；↑↓ 循环、Enter 打开、Esc 返回后可以继续输入正文 |
| 项目扫描中关闭面板、移除项目、重开面板；项目含被排除目录或不可读目录 | 工作可取消，重新打开重新扫描；不会创建索引；不完整时显示提示，文件选择仍可用 |
| Ctrl+Shift+P 搜索中文命令或英文 ID；在零标签状态执行命令 | 搜索、当前快捷键、不可用状态一致；新建等全局命令正常，依赖文件的命令置灰 |
| Ctrl+Shift+T 恢复普通草稿、选区及磁盘文件；重复打开相同路径；连续关闭超过 20 个 | 草稿文本恢复，未修改文件读取磁盘最新内容，无重复标签；数量和 16 MiB 文本预算生效 |
| 全部保存混合普通文件、未命名文件、Office 与未激活大文件草稿 | 依次保存；取消另存为或制造磁盘冲突后停止，剩余修改保留；不会在保存中退出 |
| 深／浅主题、900×560 小窗口下主菜单、子菜单和 JSON 工具栏 | 高频操作可见，图标列对齐，二级入口可点；同步滚动仍有效；JSON 不再有单独空白工具行 |

专项与筛选性能复测：

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -run '^Test(Efficiency|EditorShortcut|DesktopExit)' -bench '^BenchmarkEfficiencyPalette20K$' ./internal/editor
```

2026-11-27 本机 Core Ultra 9 285H 的 20,000 候选文件名筛选基准约 0.74 ms／次、160 B／次（稀疏缩写匹配）。此数据只代表内存筛选，不包含磁盘遍历、打开文件和原生绘制。

本批已通过公开版和本地版全量测试，以及实际 EXE 的隔离桌面启动、关闭确认、会话恢复和重复唤起检查。日志与深浅色截图位于 `.dev/efficiency-qa`；此目录中的 EXE 为开发试用包。

## 第二批核心编辑验收

| 场景 | 预期 |
| --- | --- |
| Ctrl+Shift+F／项目与子目录右键，过滤 `*.txt;*.md`，大小写、整词和正则，非法正则 | 范围和条件生效，异常可读；结果打开对应文件并定位，不覆盖已有草稿 |
| 中文路径、二进制、不可读文件、超过 64 MiB 文件、取消、大量匹配 | 跳过有统计；结果限 5,000 处、目录项限 100,000；取消或截断显示不完整，不创建索引文件 |
| Alt 单击／拖选、Tab 和中文列宽、短行、Ctrl+Alt+↑↓、相同内容多选、拆行 | 主／次选区均绘制，短行不填充；多处输入／删除／复制／撤销重做正确，Esc 清除次光标 |
| Sublime Ctrl+D／Ctrl+Shift+L，自定义原有 Ctrl+Alt+L | 不执行旧破坏性动作，不覆盖用户自定义快捷键 |
| 编码转换、UTF-8 BOM、UTF-16、LF／CRLF／CR、混合换行、无文本修改的格式草稿 | 保存字节准确，格式变化参与未保存提示，重启和恢复关闭标签保留；不支持的字符保存失败且原文件不变 |
| 1 MiB 以上普通文件打开、保存中继续输入、全部保存、外部同时修改 | 读写走后台，按保存时快照写盘，随后输入仍为未保存；批量保存等完成，磁盘冲突不覆盖 |
| 大 JSON 连续输入、改变模式／缩进、切换标签、关闭窗口 | 新内容不被旧预览覆盖，工作可结束，预览更新期间不能导出／应用旧结果；折叠摘要与原行为相同 |
| 深浅主题、900×560 搜索弹框、编码二级菜单 | 包含／排除字段明确、无裁切，原有菜单及键盘操作通过 |

`TestCore*` 覆盖上述新增主路径，`TestJSONFold*`、`TestTextEncodings*`、`TestReopenTextEncoding*` 和现有全文回归覆盖兼容行为。

`BenchmarkCoreJSONFolds4MiB` 使用约 4 MB、12 万个单行对象的 JSON。本机 Core Ultra 9 285H 实测约 13.6 ms／次、339 B／次、7 次分配；只衡量折叠扫描，不含文件读取、缓冲区构建和原生绘制，也不代表所有嵌套形态。

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -run '^TestCore|^TestJSONFold|^TestTextEncoding' -bench '^BenchmarkCoreJSONFolds4MiB$' ./internal/editor
```

2026-11-27 已通过公开版、本地版全量测试，新增 `TestCore*` 与真实 EXE 的 `TestNativeEditorBackground` 原生检查。目录搜索和列选区截图覆盖深浅主题及 900×560 小窗口；日志与试用 EXE 位于 `.dev/core-qa`。试用构建使用独立输出目录，不替换安装目录或用户数据。

## 自动化回归

在项目根目录执行。两套测试覆盖公开版和本地构建的编辑器及打包资源。

```powershell
.\dev.ps1 -Action test -PublicRelease
.\dev.ps1 -Action test
```

| 改动范围 | 对应自动化入口 |
| --- | --- |
| 效率入口与预设 | `TestEfficiency*`、`TestEditorShortcutRebinding`，以及主菜单、模板、密码本、最近文件和指定编码 UI 回归 |
| 打开、保存和会话恢复 | `TestFileDropOpensDocuments`、`TestOpenTextFormatPrompt`、`TestSuggestOpenedFormat`、`TestSessionExternalChangesAndRecovery`、`TestSessionIMEAndExplicitClose` |
| 查找、替换和 JSON | `TestSearchReplaceCurrentFileWithMultilineInput`、`TestSearchReplaceAllOpenWithEscapesAndMixedEndings`、`TestJSONAutoWrapAndReversibleConversions`、`TestJSONFoldSummaryRenderingAndPreservation`、`TestJSONSourceKeepsFreeInput` |
| 多编码及大文件 | `TestTextEncodingsPreserveOriginalBytes`、`TestLargeTextEncodedBoundariesAndSearch`、`TestLargeEditPreservesEncodingAndMixedLineEndings`、`TestLargeEditViewportKeyboardIMEAndDraft`、`TestLargeEditStreamsSessionDraft`、`TestLargeEditReturnsToBrowsing` |
| 大文件查找替换和结果 | `TestLargeEditFloatingFindAndReplace`、`TestLargeEditSearchMatchesNormalizedText`、`TestLargeEditSearchAcrossPiecesAndDenseReplace`、`TestLargeEditGroupedSearchResultsReveal`、`TestSearchResultsRenderWideLineAtHighDPI`、`TestClosedSearchResultsReleaseAndRefill` |
| 链接打开和落盘 | `TestLinkedFileWithHTTPSRedirectAndDifferentFormats`、`TestLinkedFileSaveChoiceKeepsOriginalBytes`、`TestLinkedFileDraftsAndAttachmentsAfterRestart` |
| 标签、项目和会话恢复 | `TestPinnedGroupRestoresPinsAndAllowsExplicitClose`、`TestMultipleProjectsThroughUIAndSession`、`TestMergeRestoredWindowsKeepsSeparateDraftsAndGroupIDs`、`TestLegacySessionRestoresImportedWindowsIntoTheMainWindow` |
| 项目文件操作 | `TestProjectCreateOnCompactFolder`、`TestProjectRenameThroughContextMenu`、`TestProjectDeleteConfirmation` |
| 密码本 | `TestPasswordVaultAuthenticatedStorage`、`TestPasswordVaultImportFormats`、`TestPasswordVaultOptionalMasterPassword`、`TestPasswordVaultTimingOptions`、`TestPasswordVaultDeleteFromContextMenu`、`TestPasswordVaultSidebarNavigation`、`TestPasswordVaultArchiveRestore` |
| 图片 OCR 和 AI 识图 | `TestImageOCRIsOptIn`、`TestImageOCRPixels`、`TestImageAIOnlySendsCurrentImageOnStart`、`TestImageAICancelsAnInFlightRequest` |
| 设置和 AI | `TestEditorSettingsApplyAcrossWindowsAndRestore`、`TestEditorShortcutRebinding`、`TestAIHistoryRestoresReviewAgainstOriginalDocument` |
| 退出与保存确认 | `TestDesktopExitSaveConfirmation`、`TestDesktopExitSaveConfirmationSetting`、`TestSaveConfirmationCanBeDisabledAndRestored` |
| 侧栏设置 | `TestSidebarPreferencesAndTemplatePanel`、`TestSidebarAcrossWindowsAndSession`、`TestSidebarButtonsWithoutDocumentAndAlignment`、`TestSidebarCollapsesWithoutVisibleButtons` |
| 模板与翻译 | `TestDocumentTemplatesThroughUI`、`TestLocalTranslationThroughUI`、`TestSelectionTranslationAIThroughUI`、`TestDownloadedDictionaryThroughUI`、`TestDictionaryDownloadIntegrityAndCleanup`、`TestAITranslationWithoutDictionary`、`TestDocumentTranslationStreamsInSplit`、`TestDocumentTranslationChunksPreserveBoundaries` |
| 离线组件与压缩下载 | `TestOfflineComponentIntegrityAndCleanup`、`TestOfflineTranslationOptIn`、`TestOfflineDownloadStopsWithPanel`、`TestDictionaryCompressedTransfer`、`TestDictionaryDownloadStopsWithPanel` |
| Git | `TestProjectGitStageCommitPushFetchAndPull`、`TestGitPanelUsesOpenedProjects`、`TestGitCommitChecksDiskAndDraft`、`TestGitCommitChecksLiveUpstream` |
| 保存冲突与外部变更 | `TestSaveConflictActions`、`TestLargeEditSaveConflictActions`、`TestOfficeSaveConflictReload`、`TestWorkflowExternalChangesAndFollow` |
| 打开方式、便携数据与项目栏 | `TestEditorOpenWithRegistration`、`TestDataLocationSettingsAndMigration`、`TestLegacyDefaultDataMigration`、`TestDefaultDataLocationPortableFolderAndExistingCopies`、`TestLegacyDefaultMigrationFailureKeepsActiveDirectory`、`TestProjectTreeToolbarExpandsCollapsesAndReveals` |
| 应用内更新 | `TestUpdateConditionalRequestAndPersistentCache`、`TestUpdateAutomaticChecksShareWorkAndRespectOptOut`、`TestUpdateHomeIndicatorSkipAndManualCheck`、`TestUpdateDownloadContinuesAcrossWindowsAndCleansCancellation`、`TestUpdateDownloadsVerifiedExecutableAndPreservesPrevious` |
| 本地历史和存储管理 | `TestLocalHistoryCapturesOverwrittenBytes`、`TestLocalHistorySnapshotSizeLimit`、`TestLocalHistoryRetentionAndClear`、`TestLocalHistoryThroughStorageSettings`、`TestEditorStorageCountsAndClearsCache`、`TestHistoryCompareFromEditorAndProject`、`TestHistoryComparisonEditsCurrentBuffer`、`TestHistoryComparisonLargerText`、`TestHistoryComparisonBoundsAndUndo`、`TestHistoryDiffRetainsFourContextLines`、`TestHistoryDiffPreservesLineBoundaries` |

## Windows 原生检查

按改动范围选择命令，分别执行。`native-smoke.ps1` 在隔离桌面运行，日志默认写入 `.dev/native-smoke.log`。

```powershell
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeOpenTiming
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeStartupFrame
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeOfficeEditing
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeDocumentOutline
.\tools\native-smoke.ps1 -TestName TestNativeSearchDrag -Scale 1
.\tools\native-smoke.ps1 -TestName TestNativeSearchDrag -Scale 2
```

`TestNativeOpenTiming` 检查 Excel、PDF、PowerShell 和 Git 是否进入可用状态，也检查临时链接 PDF 的渲染及字节范围请求。涉及托盘或重复启动时，将 `VIVA_EDITOR_TEST_EXE` 指向打包后的 `EditorX.exe`，再运行 `TestNativeEditorBackground`。

## 手工验收

模板与翻译的界面截图可设置 `VIVA_PREVIEW_DIR` 后运行 `TestTextAssetsPreviews`，覆盖深浅色、900×560 小窗口、保存模板、译文预览、词库下载卡片、离线组件下载、无文档侧栏和设置双列对齐。真实词库验证将 `EDITORX_DICTIONARY_SOURCE` 指向已下载的固定版本 `ecdict.csv`，或将 `EDITORX_DICTIONARY_GZIP` 指向原始 gzip 响应体，运行 `TestInstalledDictionaryFromRealSource`，检查实际传输字节、下载校验、安装大小和常用单词／词形命中；该用例不会自动访问外网。

首次运行用独立数据目录，确认左侧主菜单和项目栏展开，翻译、模板库、密码本和 TodoX 入口默认显示。点 TodoX 入口确认直接进入待办。手动关闭内置 TodoX 后，从入口打开启用弹框，取消后保持关闭。用 Ctrl+B 收起后重启，确认恢复栏位状态。在没有打开文件时打开侧栏开关，确认设置页和空白页立即显示相应按钮，保存／查找／折行置灰，AI／Git／终端和模板入口可用。核对两列开关对齐和深浅主题的开关状态。切换左右位置，确认面板随之移动，重启验证。模板侧栏中选择、填写、预览并新建或插入，确认编辑区可继续操作。

翻译面板直接显示「AI 翻译」和「本地翻译」。无任何下载时用已配置的服务翻译，核对请求中的原文、方向和匹配术语。单服务直接开始，多服务先选择。通过「词库管理」验证下载进度、取消、失败重试和移除。用 `hello`、`files` 和一段英文复测词义参考和整句译文，保存的项目译文优先命中。

通过词库管理主动安装组件后，用「本地翻译」验证中英两个方向的短句、段落和带占位符的多行原文。检查替换、撤销及占位符验证。返回翻译面板时下载继续，取消或关闭面板后清理临时目录。完成或取消后检查离线子进程退出，并从词库管理移除已装组件。

分别在 Markdown 和纯文本正文右键点「整篇翻译」，检查有无选区都能打开分屏，顶部工具栏没有此入口。手动开始后用测试服务分多次推送译文，检查首段在请求完成前显示、长文分段、代码块保留、停止后保留已输出内容，以及切换标签后译文留在原标签。用译文栏的关闭按钮退出分屏。

在正文右键或按 Shift+F10，检查选区和历史记录对应的菜单项是否可用。复测剪切后撤销、重新粘贴、查找、替换及转到行。对照按页浏览和完整编辑中的全选范围。

### 项目文件、密码本和图片

| 检查项 | 操作与预期 |
| --- | --- |
| 项目内新建 | 在合并目录末级右键新建文件，分别选自定义、常见格式和模板。自定义名称可带任意合法后缀，也可省略后缀。检查实际落盘目录，再新建子目录。 |
| 项目重命名与删除 | 用临时项目验证同名冲突及取消删除。重命名含有已打开文件的目录后，从原标签保存到新路径并检查未保存内容。删除确认后到 Windows 回收站核对目标。 |
| 密码本导入和分组 | 用虚构网站、账号和密码验证文本及 Markdown 表格识别。检查一个站点的多个账号都保留、候选可编辑、右键可创建子分组、重命名和确认删除。 |
| 主密码与恢复 | 在独立数据目录验证不设主密码、开启和关闭主密码、8 字符边界及眼睛显隐。用测试密码验证忘记密码后归档和新建，再分别验证恢复旧库及合并当前库。 |
| 密码本锁定与剪贴板 | 初次创建检查 5 分钟闲置锁定、20 秒剪贴板清理。复制虚构密码后切回编辑器，立刻 Ctrl+F、Ctrl+V，能查询文本中的同一条虚构密码。验证离开和自动锁定后清理仍按计时执行，期间复制的新内容保留。验证自定义时长与关闭开关。自动化入口为 `TestPasswordVaultCopyThenFind` 和 `TestPasswordVaultTimingOptions`。 |
| 中英 OCR | 新数据目录打开中英文夹杂的图片，经「识别文字」主动下载组件。安装后识别，验证选区复制、复制全文，以及任务结束后识别子进程退出。 |
| AI 识图 | 使用本地测试服务记录请求。打开图片和弹窗时无图片请求，点击开始后接收当前图片。分别检查提取文字、解读内容、取消，并在未安装 OCR 时验证。 |

## 实际模型与网络验证

以下为显式启用的较大验证，默认测试不下载任何组件。缓存归档需采用 `offline_translation_packages.go` 中的官方文件名，全部位于项目 `.dev` 下。

```powershell
. .\tools\dev-env.ps1
$go = Initialize-VivaDevEnvironment $PWD.Path
$env:EDITORX_OFFLINE_DOWNLOADS = Join-Path $PWD.Path '.dev\offline-translation\downloads'
$env:EDITORX_OFFLINE_DATA = Join-Path $PWD.Path '.dev\offline-translation\data'
& $go test -mod=vendor -tags editorx_public -run '^TestOfflineTranslationRealModels$' -count=1 -v ./internal/editor
```

该用例通过真实安装器验证缓存包，测中英双向各短句与段落、占位符／换行、超时取消，并执行真实模型的界面翻译、替换和撤销。记录写入指定数据目录的 `offline-measurements.json`，不是模拟译文。

运行 `TestOfflineTranslationNetworkInstall` 可从词库管理下载、翻译并移除英译中组件，临时数据在测试后清理。设置 `EDITORX_OFFLINE_DOWNLOADS` 可回放上述官方归档，或设 `EDITORX_OFFLINE_NETWORK=1` 通过生产客户端真实下载约 102 MiB。传入 `-timeout=150s`。普通全量回归可不设置这些变量。

可在新 PowerShell 中执行以下命令创建用于测试的公开版及其数据目录。测试旧版升级时，将旧版 EXE 放到另一个独立目录，并为它指定新的测试数据目录。

```powershell
.\dev.ps1 -Action build -PublicRelease -OutputDirectory .dev\qa\public
$env:VIVA_EDITOR_DATA_DIR = Join-Path $PWD '.dev\qa\public\data'
& .\.dev\qa\public\EditorX.exe
```

| 用例 | 操作 | 预期 |
| --- | --- | --- |
| F-01 打开、输入法与保存 | 将 UTF-8 BOM + CRLF 文本、`.xml`、`.md` 和无后缀文件拖入窗口。用拼音输入法提交「中文编辑」，再退出一次尚未提交的组词。保存并重新打开。用另一程序修改原文件后再次尝试保存。 | 标签类型正确，可手动指定语法。已选汉字只出现一次，取消组词后没有残留，光标可见。原有 BOM 与 CRLF 保存后仍在。外部修改触发冲突，保留磁盘内容和当前缓冲。 |
| F-02 多行查找和替换 | 在两个临时文件中分别写入相邻两行 `alpha` 和 `beta`，再放入一个不匹配的标签。按 Ctrl+F 粘贴两行原文，拖动浮窗标题栏，执行「查找全部已打开文档」后双击结果定位。按 Ctrl+R，用两行 `甲` 和 `乙` 进行当前文件替换，再执行「替换全部已打开文档」。分别撤销。 | 查找结果按文件分组，双击可定位到匹配，浮窗拖动跟随鼠标。替换按所选范围生效，第三个标签不受影响，撤销能逐文件恢复。 |
| J-01 JSON 双栏和转换 | 新建 JSON，分别从左右两栏粘贴下方样例。编辑嵌套字段并临时删掉一个结构字符，再补回。切换 2 和 4 空格，折叠对象和数组，切换压缩，点两次「更多 → 去转义」。 | 两侧可复制和编辑。左侧原样保留粘贴和输入，在大括号／数组中连续回车、添加空行和 Tab 后不能被自动清除。格式化显示在右侧，主动编辑右侧才同步回原文。保存、撤销重做和重启均保留左侧内容。遗漏结构字符时保留输入。折叠显示 `Object{...}` 和 `Array[2]`，右侧压缩结果只有一行，长内容可自动折行显示。去转义显示嵌套数据，再点一次退出预览，源文语义保持一致。 |
| T-01 标签、分组和项目 | 拖入两个不同目录和三份文件。双击标签和组名重命名并回车，分别拖动标签与整组，固定其中一组。执行批量关闭，然后显式关闭该组，再移除一个项目。 | 拖动与展开、收起有效。批量关闭跳过固定项，显式关闭可移除固定组。移除项目不删除磁盘文件。关完所有标签后主界面仍可打开文件。 |
| S-01 应用配置与会话 | 打开文件和有内容的未命名草稿。在「关于」导出配置 JSON，修改偏好后导入。点击恢复默认配置，先取消，再确认。正常退出并重新打开。 | 取消时设置未变。确认后偏好恢复默认，文件和草稿仍可编辑，重启后会话恢复。 |
| S-02 托盘和重复启动 | 使用一个测试数据目录，设置关闭时隐藏，再关闭最后一个窗口。再次运行同一个 EXE，并从命令行传入一个文件。切换到关闭即退出，再关窗。 | 隐藏时重复启动只唤起已有窗口，命令行文件在已有实例打开。关闭即退出后进程结束，下次启动能恢复会话。 |
| S-03 数据目录迁移 | 将试用 EXE 放在独立测试目录，使用默认 `data`，创建未保存草稿并改一项设置。在「存储管理 → 应用数据」点「更换位置」并选择空文件夹，先取消一次，再重新选择并迁移。另试非空目标。 | 重启后草稿和设置从新目录恢复，原数据可作为备份。非空目标保持原有文件。打开 HTML 预览后，WebView2 缓存位于系统临时目录，关闭后清理。 |
| L-01 临时打开和另存 | 用测试 HTTP 或 HTTPS 地址依次打开小型 JSON 和 PDF。重新打开链接，选择「保存并打开…」并取消选址，再另存到指定路径。另对一个临时文本做修改并重启。 | 仅查看时只有临时标签，无自动下载副本，重启时不恢复。取消不会生成文件，指定路径保存时原始字节一致。编辑过的文本能作为草稿恢复。PDF 首屏渲染，可另存原件。 |
| D-01 文档和预览 | 打开带两级标题的 Markdown、HTML（带本地图片）、图片、带公式的 XLSX、带书签的 PDF、带两级标题的 DOCX。点击大纲、切换深浅主题、缩放，在 Excel 修改单元格并保存重开。 | Markdown 左侧大纲可全部展开或收起，分屏可同步滚动。HTML 相对资源正常加载，源码可编辑。图片可缩放。PDF 和 DOCX 显示文件名，标题可跳转。两种主题下阅读正常，Excel 改动保存。公开版 DOCX 只读，本地版可在测试副本上修改并保存。 |
| P-01 设置和 AI | 新数据目录中验证跟随系统主题、右下角深浅切换。修改字体、折行类型、JSON 缩进和快捷键后重启。打开 AI 模型选择，点击搜索与配置输入框。使用测试服务或已配置的本机 CLI 发送普通问题，拖选文字复制，重启后查看对话。 | 设置自动保存，重启生效。输入框聚焦时无白色外圈，模型菜单有选中反馈。问答文字可选取与复制，对话仍可接续。 |
| G-01 Git 分支和文件联动 | 准备两个含不同文本内容的本地分支，其中一支独有一份文件。打开共用文件和独有文件，从面板切换分支和新建分支。再编辑一个已打开文件，执行不会覆盖磁盘修改的切换。使用本地 bare 仓库验证提交、推送、获取和拉取。 | 分支名、项目树和干净缓冲更新。消失的文件保留为草稿，未提交的编辑缓冲不丢。如果 Git 拒绝切换，显示原因并保留当前状态。 |
| U-01 从旧公开版升级 | 在独立目录运行 `v0.32.10`，创建一个草稿。在「设置 → 关于」依次选择「检查更新」「下载更新」「更新并重启」。 | 重启后「关于」显示目标版本，草稿保留，成功启动后旧 EXE 回退副本会清理。校验失败、替换失败和回退由自动化验证。 |

JSON 样例使用合成数据，可直接粘贴到任一栏。

```json
{"msg":"交易成功","payload":"{\"body\":\"{\\\"enabled\\\":true}\"}","items":[{"id":1},{"id":2}]}
```

## 大文件复测

### 大文件和全文查找回归

在项目根目录执行以下命令。首次复测时先生成公开版内嵌资源，默认夹具由测试生成。

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
.\tools\web-assets.ps1 -PublicRelease
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -run '^Test(LargeEdit|LargeText|LargeFindAll|TextEncoding|Search|ClosedSearchResults)' ./internal/editor
```

| 检查项 | 操作 | 预期 |
| --- | --- | --- |
| 打开与跨视口编辑 | 打开 64 MiB 以上的本地 .out，先翻页再进入完整编辑。跳到末尾，用中文输入法输入，选择跨视口复制，撤销和重做。 | 浏览页与完整编辑位置连贯，光标、行号和选区按全文计算，组词取消或撤销后正文恢复。 |
| 编码与行尾 | 分别用 UTF-8 BOM、UTF-16、GBK／GB18030 和混合行尾样例打开、查找和保存副本。手动改编码重读一次。 | 边界处字符和换行完整，保存回原编码、BOM 和行尾。 |
| 共享浮窗 | 从工具栏及 Ctrl+F、Ctrl+R 进入查找和替换。测试 Ctrl+Enter 输入多行、Enter／Shift+Enter 导航、F3 跳转及 Esc 返回。 | 完整编辑和普通文档共用浮窗。跨视口命中可定位，Esc 后可继续输入正文。 |
| Unicode 和正则 | 测普通字面量的全词和大小写，放置跨读取边界的中文及 `ſDK`。在 CRLF 样例测试行首、行尾、EOF 空匹配和捕获组替换。 | 匹配范围、实际顺序和计数与同样内容的普通文档一致，字符边界完整。 |
| 批量替换 | 同时打开普通文本和完整编辑日志，查找并替换全部打开文档。使用密集命中夹具测超过结果显示上限的替换。 | 两类标签的内容和计数正确，每个标签可单步撤销批量替换。发生关闭或版本变化时提示重新操作。 |
| 分组与高 DPI | 同一行放两处命中，做一个带 CJK、制表符和 emoji 的长行，在 Windows 200% 缩放下横向滚动到末尾。 | 结果按文件与行分组，匹配次数保留两次。末尾文字和高亮可见，双击结果和 F3 均跳到准确位置，无渲染错误。 |
| 草稿与磁盘冲突 | 修改两处，退出并恢复。用大补丁导出 ZIP，再用独立数据目录导入。另用副本在编辑期间从外部改动原文件。 | 草稿和位置恢复。原文件变动时覆盖保存受阻，可另存或导出草稿，原内容可核对。 |
| 关闭后的引用释放 | 搜索后保持结果面板开着，关闭大文件并再开另一份文件。 | 已关文档的结果与暂存清理，剩余文件的结果继续可用。 |

桌面 `catalina.out` 的固定样例为 178,691,302 字节。可以选跑真实文件的结果测试。该用例只读样例，查找 `fee_type` 预期为 9,410 处命中及 4,705 行结果。

```powershell
$env:VIVA_SEARCH_RESULTS_LOG = Join-Path ([Environment]::GetFolderPath('Desktop')) 'catalina.out'
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -v -run '^TestLargeEditGroupedSearchResultsReveal$' ./internal/editor
Remove-Item Env:VIVA_SEARCH_RESULTS_LOG
```

### Windows 原生响应和关页内存

使用独立 PowerShell 7 窗口在项目根目录运行。首次运行前先用 `.\tools\web-assets.ps1 -PublicRelease` 生成公开版内嵌资源。样例需含 `Cache-Control: no-cache`。测试先复制文件，每轮在隔离桌面启动独立进程，在副本中验证跳转、输入、撤销重做、查找及流式保存。

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
$env:VIVA_LARGE_EDIT_FIXTURE = Join-Path ([Environment]::GetFolderPath('Desktop')) 'catalina.out'
$runDirectory = Join-Path $PWD '.dev\large-edit-check'
New-Item -ItemType Directory -Path $runDirectory -Force | Out-Null
$testExe = Join-Path $runDirectory 'editorx-large-edit.test.exe'
& $editorxGo test -mod=vendor -tags editorx_public -c -o $testExe ./internal/editor
if ($LASTEXITCODE -ne 0) { throw '完整编辑原生测试编译失败' }
if (!('VivaIsolatedDesktop' -as [type])) {
    Add-Type -Path (Join-Path $PWD 'tools\IsolatedDesktop.cs')
}
for ($round = 1; $round -le 3; $round++) {
    $log = Join-Path $runDirectory "round-$round.log"
    $exit = [VivaIsolatedDesktop]::Run($testExe, $PWD.Path, $log, 48, 'TestNativeLargeEdit')
    Get-Content -LiteralPath $log -Tail 8
    if ($exit -ne 0) { throw "完整编辑原生测试失败（第 $round 轮）" }
}
```

记录 `LARGE_EDIT` 行中的首屏、输入、查找和保存用时，比较进入完整编辑前、编辑期间峰值与关闭标签 3 秒后的进程私有内存。v0.36.0 在同一份日志上的范围为首屏 164–166 ms、全文查找 283–299 ms、峰值约 212 MiB、关闭后 166–172 MiB。跨机器比较时注明源码提交或 EXE 版本，以及 Windows、样例大小和缩放。 [实测口径及基线](large-files.md)

项目树打开 Office、PDF 等大文件时，使用 `.\tools\large-open.ps1 -Runs 3`，比较 `.dev/large-open-*/results.csv` 中同一份样例的记录。计时从项目树点击开始，文本和 Office 到首次修改生效，PDF 到首屏渲染完成。

## 自动更新检查与首页提示

使用新数据目录确认自动检查默认开启、启动约 10 秒后执行，没有自动弹窗。即使近期已有检查记录，每次重启仍重新检查；持续运行期间间隔 6 小时。断网或 HTTP 错误时自动检查保持静默，手动检查应显示失败原因。关闭「更新 → 自动检查更新」开关后停止自动请求，手动检查仍可用。

本地测试服务提供更高版本时，确认无文件的首页也显示绿色图标，左右侧栏均对齐。打开弹窗，滚动查看完整 Markdown 更新说明；「稍后」保留图标，「跳过此版本」重启后仍生效，下一个版本重新提示，手动检查可查看已跳过版本。「更新下载源」可选择 GitHub 或 CNB。验证 GitHub API 返回 403／429 后的公开页与 CNB 回退，并确认摘要缺失时只提供发布页链接。模拟 Windows 的已知 GitHub 附件下载失败，验证提示、CNB 偏好持久化和下一次的请求顺序。

多个窗口共用请求，下载时可后台继续编辑，关闭发起下载的窗口后其他窗口仍可查看进度。取消下载和退出应用均清理暂存 EXE。下载长度、SHA-256 或 PE 不符时不能安装；正常完成才显示「安装并重启」。用独立 EXE 和数据目录验收升级前保存所有草稿，保存失败时不退出不替换。设置 `VIVA_PREVIEW_DIR` 后运行 `TestUpdate` 可生成首页、更新说明、滚动到底与下载完成的实际 UI 截图，示例版本为测试夹具，并非已发布版本。

## 发布验证

本地先运行 `node --test tools/publish-desktop.test.mjs`，覆盖乱序发布、失败和取消、同名冲突、上传中断、重复补发及双站清单合并。`TestUpdateWaitsForPlatformAndAcceptsSameVersion` 和 `TestUpdateWaitsForPlatformOnPublicPages` 检查本机包缺失、同版本补齐、GitHub 公开页及 CNB 回退。

1. 使用项目的 `Desktop release verification` 工作流，在准备发布的准确提交上验证 Windows x64 和 ARM64、macOS Apple 芯片和 Intel。对本次功能执行相应自动化和手工回归。
2. 核对 Windows 两种架构各自的安装包与完整更新 EXE、从各受支持旧版生成的同架构增量包，以及两个 macOS ZIP。抽查安装、启动和版本。用独立安装目录和数据，从支持增量的旧版本升级，检查差分重建、会话与草稿恢复。用不匹配的基线覆盖完整 EXE 的回退路径。
3. 正式发布按[分平台流程](design.md#按平台发布)执行。一个平台通过而其他平台还在排队时，已通过的平台可以独立下载。重跑失败平台，检查补发没有重复上传已有文件，双站主版本和组件标签指向同一提交，清单保留已发布平台并增加新平台。检查 v0.56.9 等旧版仍有原发布页组件入口。
4. 保存各平台验证和发布任务记录，按已发布平台核对文件名、数量和 SHA-256。v0.56.14 全部通过后每站有 10 个主附件、12 个组件。[核对记录](handoff.md#最近交付)

## 第三批工作流验收

| 场景 | 预期 |
| --- | --- |
| 菜单／命令面板／正文右键打开通用对比；两份磁盘文本、两个标签、未保存草稿 | 选择明确，左侧只读快照、右侧共享当前缓冲；独立窗口可移动缩放；关闭标签释放对比引用 |
| 逐块合并、整份采用、Ctrl+Z、右侧中文输入、Ctrl+S | 一次合并可撤销，不绕过保存冲突；大改动超过撤销预算时不执行 |
| 外部覆盖、原子替换、删除／重建、程序自己的保存 | 外部变化提示，草稿不被覆盖；重读脏文本二次确认；自己的相同文件不误报 |
| 重读进行期间继续编辑，保留当前内容后保存 | 新修改保留；保留操作不绕过原文件哈希检查 |
| 日志追加、截断、删除／重建、暂停／翻页／查找、切换完整编辑 | 只保留末页且字符完整，暂停后不再覆盖视图；不生成日志副本；关闭标签关闭监听 |
| 宏录制输入、粘贴、删除、缩进、移动、中文输入法；命名保存后重开管理 | 步骤可重放，组合候选不进入宏；背景计算后一次应用，Ctrl+Z 撤销整次操作 |
| 宏重复、相对位置越界、输出／步数超限、取消、源文本变化 | 失败不部分修改原文；不记录跨文件／多光标／外部命令 |
| 自定义工具参数含中文／空格、选区标准输入、非零退出、取消、输出超过上限 | 参数边界和输入保留；错误与输出可读；取消结束进程；结果限 1 MiB，预览限 16 KiB |
| UTF-8 → GB18030／UTF-16 LE／UTF-16 BE → UTF-8，中文和 😀、CRLF | 固定目标字节与 BOM 准确，补充平面字符和换行不丢失；无法表示字符时原文件不变 |
| 深浅主题、900×560 小窗口，有工具输出时继续操作 | 字段含义明确，弹框内部滚动，底部保存按钮始终可用 |

专项命令（在仓库目录）：

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
$env:VIVA_PREVIEW_DIR = Join-Path $PWD '.dev/workflow-qa'
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -run '^TestWorkflow' ./internal/editor
.\dev.ps1 -Action test -PublicRelease
.\dev.ps1 -Action test
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeHistoryComparisonWindow
```

截图与日志输出到 .dev/workflow-qa，开发试用包使用该目录下 public/EditorX.exe，不替换安装目录或日常 data。普通全量测试不会运行需隔离桌面的原生测试，使用上面的 native-smoke 命令单独复测。

2026-11-27 本批已通过公开版／本地版全量测试、最终工作流／历史比对／大文件专项、原生 TestNativeHistoryComparisonWindow 和实际试用 EXE 的 TestNativeEditorBackground。日志轮转共享读取与原路径重建连续复测 5 次通过，跟随状态确认不启动全文行号索引。GB18030／UTF-16 LE／BE 用固定字节、中文、😀、BOM 和 CRLF 验证往返。验证清单与 SHA-256 见 .dev/workflow-qa/verified.json；这些是有界回归验证，不代表无限时长的内存稳定性证明。
## v0.39.0 发布检查

2026-11-27 公开版与本地版全量测试通过；公开版 Windows 原生检查覆盖 Excel 编辑保存、DOCX 预览、PDF 大纲、文件拖放和独立历史对比窗口移动缩放。资源循环测试已适配后台打开：通过完成回调记录实际标签，所有文件打开后才进入关闭阶段，避免把原活动标签当作尚未完成的新文件。

七种混合文件连续打开关闭 6 轮，每轮关闭后标签数为 0、goroutine 回到 3；第 3～6 轮 GC 后 Go 堆约 13.9 MiB，窗口关闭后约 4.1 MiB、goroutine 为 2。恢复关闭标签的有限内存保留属于预期行为。这是有界资源回归结果，不替代长时间运行观测。发布日志和公开 EXE 保存在 `.dev/release-0.39.0`，不进入源码发布。

## Git 审阅与编辑深度回归

- `TestGitReviewRepair` 系列检查贮藏建分支拒绝覆盖被忽略的配置，合并暂存区提交核对双父提交，普通拉取遵守仅快进配置，更新报告使用实际获取的提交，推送默认使用配置指定的远程与分支，以及单地址推送失败后重试保留原提交和地址。
- `TestGitReviewedScope` 系列使用本地仓库验证 URL 重写、窄获取映射下的默认推送分支、发送前核验失败的原范围重试、切换钩子新建的忽略文件保护、切换更新报告后清除上一仓库的差异，以及回退后的备份分支入口。
- `TestGitPinnedTransfer` 系列覆盖手动选远程时的默认分支、远端回退后拒绝扩大重试范围，以及从贮藏建分支后恢复不同的暂存和工作区版本。回退界面用例还验证文件差异使用确认中的两个提交。

- `TestGitGuardUpdateBackup` 验证远端新增同名配置时保留被忽略文件，拒绝在仓库内备份和移动刚暂存的文件。移走冲突项后重新检查，分别核对备份和更新后的正文。
- `TestGitGuardRemoteMapping` 验证两个远端分支指向同一提交时只删除选中的分支，映射变得不唯一时停止，首次推送后回读真实上游。
- `TestGitGuardCommitHook` 验证钩子额外暂存文件时，按文件提交、暂存区提交、追加到历史和最新提交都保留原 HEAD 及暂存内容。
- `TestGitGuardBatchRetry` 验证批量推送单地址失败和多地址部分成功后新增本地提交，重新审阅并确认时只向失败地址推送原截止提交。
- `TestGitGuardLinePreview` 覆盖以 `++ TODO` 开头的新增行、两个预览栏独立的增删统计和长行展开、收起。
- `TestGitGuardRebaseKeepsOtherBranch` 验证仓库启用 `rebase.updateRefs` 时，变基更新保留未选中分支的提交。
- `TestGitGuardRelativePushAddress` 验证相对推送地址与远程同名时，只向所选本地路径发送。
- `TestGitGuardCommitLockRechecksSelection` 验证提交锁取得后重新核对文件和暂存区，审阅过的文件或内容变化时保留原提交和暂存区。
- `TestGitScopePartialHook` 验证提交钩子重新暂存整文件会停止按行提交，合法提交说明钩子、CRLF 及其他文件的暂存内容保留。
- `TestGitScopeResetCaseTree` 和 `TestGitScopeResumeFixup` 覆盖目标版本大小写冲突、文件与目录同名及创建追加提交后遇到忽略文件，移走冲突文件再继续时不得重复提交。
- `TestGitScopeUpstream` 和 `TestGitScopeRetryTags` 验证自定义获取映射、审阅后上游变更、多地址推送部分成功后新增提交和标签不进入单地址重试。

### 更新、提交和托管协作

- `TestGitProtectPartialEOF` 覆盖未带换行的末行后只提交下一行，核对临时索引预览、最终提交、剩余差异及相邻纯删除块不预选。
- `TestGitProtectReplayPaths`、`TestGitProtectKeepIndex` 覆盖大小写不同的忽略配置、只在重放中途出现的文件和暂存区单独版本，核对磁盘、提交头和索引。
- `TestGitProtectPushDestinations`、`TestGitProtectTagsOnly` 用临时远程验证多地址部分成功、单地址重试保留截止点、仅标签推送不移动分支或推送截止点后的标签。

- `TestGitSafetyPartialLines`、`TestGitSafetyPartialLocalOnly` 核对连续替换时提交与剩余内容的顺序、侧栏草稿、窄屏项目栏、返回后保留选区和仅提交本地。
- `TestGitSafetyResetIgnoredPaths`、`TestGitSafetyFixupKeepsOtherCommits` 检查预览后新增的忽略文件、目录冲突、干净工作区正常重置及已有独立 fixup 提交保留。
- `TestGitSafetyLimitedRetry`、`TestGitSafetyPushTargetsAndTags`、`TestGitSafetyPullSource`、`TestGitSafetyUpdateSettings` 检查变基后截止点失效、临时目标保留上游、标签清单变化、拉取地址变化、获取地址脱敏及本次更新与持久偏好分离。

- `TestGitActivityUpdateCommitAndRecovery` 在临时仓库更新两条提交，打开本次更新，普通提交后从提示进入推送，远端领先时变基，返回审阅并取消。核对旧记录仍指向原范围。
- `TestGitActivityProtectedAndLimitedPush`、`TestGitActivityBatchPushReview` 验证指定提交、附注标签、保护规则、租约失效、跨仓库默认不选和确认后逐仓库推送。
- `TestGitActivityPartialCommit` 验证同一文件的未选改动保留、其他文件的暂存不受影响，另一任务中未变化的块可继续读取，已变化的块拒绝套用。另测首提交身份配置、模板前缀、长度、TODO、工作区整理及过期快照。
- `TestGitActivityRepositoryPlans`、`TestGitActivityBranchManagement`、`TestGitActivityHistoryEdits`、`TestGitActivitySubmodules` 验证撤销和反向应用、批量还原时版本改变、忽略路径转义、附注标签、指定拉取、上游更换、远程分支删除保护、工作树移除、追加改动、软重置、从贮藏建分支和子模块更新。
- `TestGitActivityIndependentShelf` 验证原贮藏栈保持不变、恢复单文件、拒绝覆盖已存在的未跟踪文件、应用后回看及删除。日志和控制台测试核对引用定位、行历史和命令摘要不含提交正文。
- `TestGitActivityHostingReview` 使用模拟传输验证 GitHub、CNB 的账号仓库、请求、文件、行号、评论预览、发送格式和过期版本拦截。真实账号写入由用户在自己控制的仓库验收。

- `TestGitReviewPartialStageHistory`：两个远隔改动、逐块暂存与取消、拒绝旧补丁、工作区字节不变、根提交及普通提交历史、中文空格路径和重命名。
- `TestGitReviewUIAndConflictUndo`：差异窗口按钮、历史按需读取、diff3 标记、保留双方与单次撤销。
- `TestGitWatchAndConflictResolution`：真实临时仓库制造冲突、保存并暂存解决、外部提交与文件变化自动刷新、关闭面板释放监听。
- `TestGitPullWithStashFromBlockedDialog`：查看阻止更新的文件和差异，确认贮藏并拉取，核对未跟踪文件、暂存区和操作记录。
- `TestGitPullWithStashRestoresAfterMerge`：保留待恢复备份，合并完成后恢复并报告二次冲突，核对贮藏仍可读取。
- `TestGitHistoryCherryPickAndRevert`：右键审阅并拣选提交，处理冲突后继续，再从历史撤销新提交。
- `TestGitTaskListStashKeepsOtherStagedFiles`：验证列表归属持久化和提交范围，确认按列表贮藏时只影响所选文件，其他已暂存或未跟踪文件保留。
- `TestGitBatchUpdateKeepsIndependentOutcomes`：从两个本地远程更新，确认一个仓库的冲突不妨碍另一个仓库快进，从结果打开发生冲突的仓库。
- `TestGitCommitGraphFollowsParentsAcrossFilters`：检查合并的双亲连线、分页延续和筛选后的断点。
- `TestGitPullConflictDialogResolvesFilesAndContinues`：分叉分支通过更新快捷键拉取，显示右下角失败提示和冲突列表。逐个解决文本、删除和二进制冲突后继续合并，核对暂存内容、合并提交的双亲和成功提示。
- `TestEditingDepthFoldsAndCompletion`、`TestEditingDepthSplitAndNavigation`、`TestEditingDepthKeyboardColumn` 覆盖通用折叠、Alt+/ 手动补全与撤销、左右编辑焦点、同文件共享撤销、位置前后导航、Alt+Shift 列选择与一次撤销。
- `TestEditingDepthReleasesClosedBuffers`：关闭分屏／冲突编辑文件后回收编辑器对象；恢复关闭标签只保留原有有界文本快照。
- 原生用例：`./tools/native-smoke.ps1 -PublicRelease -TestName TestNativeEditingDepth`，隔离桌面直接发送 Windows Alt+Shift 方向键、文字和 Ctrl+Z，核对列选择及撤销。

专项命令：初始化 `tools/dev-env.ps1` 后执行 `go test -mod=vendor -tags editorx_public -run 'TestGitReview|TestGitWatchAndConflict|TestEditingDepth|TestSessionRestart' ./internal/editor`。截图可用 `VIVA_PREVIEW_DIR` 指定目录。整体测试、原生历史窗口和内存复测仍执行本文原有命令。

`TestDirectoryReplacementKeepsUndoBudget` 和 `TestGitConflictKeepsUndoBudget` 验证超出撤销容量时原文不变且显示错误。目录替换正常路径、未保存草稿、UTF-16/BOM/换行保留和磁盘变更拒绝由 `TestDirectoryReplacementPreservesDraftEncodingAndConflict` 覆盖。

2026-11-27 四批优化已通过公开版、本地版全量测试及最终 Git／目录替换／编辑深度专项。Windows 原生 `TestNativeEditingDepth` 验证 Alt+Shift 方向键、输入和 Ctrl+Z；`TestNativeHistoryComparisonWindow` 验证独立窗口编辑及移动缩放；最终 EXE 通过 `TestNativeEditorBackground` 的启动、恢复、退出保存确认和会话保存。六轮混合文件开关后标签均为 0，goroutine 回到 3；第 3～6 轮 GC 后 Go 堆为 14.02～14.04 MiB，关闭窗口后为 4.09 MiB、goroutine 为 2，进程退出后无残留子进程。日志位于 `.dev/memory-four-batches-20261127-102042`；试用包和截图位于 `.dev/batch-four-qa`。以上为有界回归结果，不代表无限时长的内存稳定性证明。

## IDEA 预设与输入时补全

- `TestIdeaShortcutPreset` 验证通过界面切换并保存预设。实际组合键打开文件、命令和目录替换，切换标签及导航历史，验证补全与正文和搜索框的不同 Ctrl+Y 行为。
- `TestAutomaticCompletionSettingsAndTyping` 验证开关默认开启、显式关闭后持久化、最后一键后延迟、Enter 换行、Tab 补全词中后缀、单次撤销及输入法提交后点选候选。
- `./tools/native-smoke.ps1 -PublicRelease -TestName TestNativeEditingDepth` 验证 Windows 的 Alt+/、Ctrl+Alt+Space、Ctrl+Y、无额外输入时自动弹出及 Tab 接受。
- 在仓库目录初始化 `tools/dev-env.ps1` 后，运行 Go 测试的 `-run '^$' -bench '^BenchmarkAutomaticCompletionCandidates$' -benchmem ./internal/editor` 测量一次候选扫描。约 15.5 MiB 的缓冲区实测每次 0.050～0.053 ms，分配 32 B。基准只计扫描开销。

## 快捷键预设与界面语言

- `TestVSCodeShortcutPreset` 从界面选中 VS Code 后验证持久化，并执行当前文件替换、目录替换、多光标、双向复制行、列选择、删除行和终端快捷键。
- `TestShortcutSearchAndPyCharmPreset` 验证全局设置和快捷键分类内搜索，以及 PyCharm 预设和键位持久化。
- `TestMenuLanguageUIAndPersistence` 验证简体中文默认值、从设置切换到英文、同一实例窗口同步、通过英文菜单执行查找、全选和复制项目文件路径、下一次加载沿用英文和切回简体中文。
- `TestNativeEditingDepth` 在 Windows 原生编辑区检查 VS Code 的复制行和终端组合键。`TestNativeTerminalInput` 验证终端获得焦点时可用 Ctrl+反引号收起，重新打开后继续向同一会话输入。

## Git 和密码本侧栏

- `TestGitCommitSidebarGroupingAndTerminal` 使用临时仓库验证默认目录分组、连续目录压缩、文件状态文字和父目录、文件／目录／全选的即时勾选、忽略文件、展开／折叠，以及向本地 bare 仓库提交所选文件并推送。勾选期间确认不创建 Git 请求、实际暂存区不变，刷新后保留选择。检查 Git 与终端能同时显示，900×560 下中英文操作入口均可点击。
- `TestGitSidebarKeepsPartialStageExplicit` 验证已有部分暂存的文件默认不勾选，通过“更多提交操作 → 仅提交暂存区”只提交已暂存部分，未暂存内容保留在工作区。
- `TestGitSelectedCommitPreservesUnselectedIndex`、`TestGitSelectedCommitInitialAndAmend` 验证普通提交、初始提交、修改上次提交、重命名、删除和特殊路径，所选文件的磁盘内容进入提交，未选文件的暂存及工作区内容保持原样。
- `TestGitSelectedCommitFailurePreservesIndex`、`TestGitSelectedCommitPostCommitInterruption` 验证提交前失败不改变索引、临时索引及锁被清理；提交后钩子被中断时仍能识别已经生成的提交，避免误报为未提交和重复提交。
- `TestGitLogFiltersPaginationAndUI` 使用超过 100 条的真实 Git 历史，验证继续加载、失败后重试不漏页、说明／哈希／作者／时间和分支／标签筛选、长说明布局、同名文件路径、复制哈希、查看差异和返回列表。截图覆盖深浅色和 900×560 小窗口。
- `TestGitWorkingReviewIncludesStagedAndUnstaged` 验证默认文件比对展示 HEAD 到磁盘的完整改动，浏览不改动索引；原有逐块暂存及取消暂存仍由 Git 审阅专项覆盖。
- `TestProjectGitShelveAndAmend` 验证搁置、陈旧索引拦截、弹出、修改上次提交和最近说明读取，并从侧栏切换贮藏列表和提交页。
- `TestPasswordVaultSidebarNavigation` 和 `TestPasswordVaultThroughUI` 验证侧栏打开时正文仍可访问，以及分组、搜索、条目详情、复制和锁定流程。

## 首页布局

- 固定三个文件后打开第四个文件，首页应额外显示一条未固定的最近文件。用 `TestOpenTabsDistinguishesFoldersAndDrafts` 核对同名文件的区分目录和草稿首行检索。900 × 560 窗口中检查“已打开文件”的行高和路径省略位置。
- 在 900 × 560 窗口中检查首页同名文件和最近打开记录的时间。清空记录默认保留固定项，勾选后才移除固定项。`TestQuickOpenAfterEmptyResults` 检查快速打开从零条恢复到唯一结果后按回车直接打开。

- `TestTablessHomeThroughUI` 验证无标签页和新建空白文档的居中欢迎区、主操作“打开项目 → 打开文件 → 更多”和下方最近打开入口、中英文按钮和无链接按钮。打开项目不会隐式创建文档。
- `TestRecentHistoryOpenRemoveAndPersist` 验证最多三个最近文件、已有标签复用、中文输入法组合时隐藏欢迎区、首次文字输入及打开历史的移除和清空。
- `TestEditorContextMenuEditing` 在欢迎区之外右击空白编辑区，验证剪切后撤销、重做和粘贴，避免把欢迎按钮覆盖编辑器中心误判为整个编辑区不可操作。
- 设置 `VIVA_PREVIEW_DIR` 后运行上述首页和 Git 测试，可生成深浅色、中英文及小窗口截图。

## AI 生成 Git 提交说明

- `TestGitCommitAIGeneratesOnlySelectedChanges` 使用本机模拟 AI 服务验证配置的服务地址、模型、认证和请求头；只发送勾选文件从 HEAD 到磁盘的完整改动，不包含未选文件、其他编辑器内容或工作目录绝对路径。生成语言跟随界面，结果可编辑并通过 Ctrl+Z／Ctrl+Y 撤销重做，HEAD 和索引保持不变。
- `TestGitCommitAIFailurePreservesDraft`、`TestGitCommitAICancelsInFlightRequests` 验证失败、主动取消、切换勾选、关闭 Git 面板和切换仓库，保留原说明并取消正在进行的请求。
- `TestGitCommitAIProfileSelection` 验证无服务配置时进入 AI 设置、返回后保留 Git 侧栏状态，以及多个已保存服务的选择；`TestGitCommitAIWaitsForStatusRefresh` 验证刷新中的旧分支结果不会填入提交说明。
- `TestGitCommitAIContextSelectedWorkingChanges`、`TestGitCommitAIContextInitialAndLimits`、`TestGitCommitAIContextBoundsDeletedBlob` 覆盖初始仓库、已暂存且继续修改、新增、删除、中文及特殊路径、重命名，以及文件数量、单文件和上下文上限。
- `TestGitCommitAIContextRejectsDirectoryPathspec`、`TestGitCommitAIContextRejectsForcedBinaryDiff` 验证拒绝目录替代文件、符号链接及被强制视为文本的二进制差异，避免读取未勾选的子文件或发送无效内容。
- 上述请求均使用本机模拟服务，不调用用户配置的真实模型账户。截图和专项日志位于 `.dev/git-ai-qa`。

2026-11-27 前一轮首页和侧栏优化通过专项、公开版与本地版完整回归。独立试用 EXE 通过 `TestNativeEditorBackground`，覆盖窗口隐藏与唤起、旧会话合并、未保存退出确认和启动退出时保存会话。该轮试用程序、截图和测试日志位于 `.dev/git-sidebar-qa`。

2026-11-27 本轮 Git 勾选提交、历史浏览与首页按钮调整通过公开版和本地版完整回归（编辑器包分别为 104.366 秒、104.120 秒）。实际打包 EXE 通过 `TestNativeEditorBackground`（7.08 秒）。试用程序与完整日志位于 `.dev/git-workflow-qa`，历史页深浅色、小窗口和差异截图位于 `.dev/git-flow-qa`。测试仓库均为临时夹具，提交及推送仅面向本地测试仓库。

## Git 独立历史窗口与项目树操作

- `TestProjectGitContextScopes` 从项目树右键操作临时仓库，验证指定目录的勾选计数、暂存、文件取消暂存、差异及提交记录，其他文件的暂存内容保持原样。
- `.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeGitLogWindow` 验证提交记录有独立的 Windows 窗口边框，窗口可移动缩放，同一范围重复打开会复用窗口，关闭历史窗口后主窗口仍然在。
- `TestPasswordVaultThroughUI` 验证条目弹框内取消新建分组可以返回原草稿，保存新分组后自动选中并保留名称和密码。

## Git 提交检查与 AI 设置返回

| 场景 | 预期 |
| --- | --- |
| 只打开仓库里的单个文件，再添加项目或移除项目 | Git 只从已添加项目选仓库。终端仍可从单文件目录打开 |
| 勾选修改上次提交并等待说明读取 | 加载提示在提交说明框内，原有说明和选择可继续使用 |
| 勾选并提交一个有未保存修改的打开文件，或在监听刷新前改写磁盘文件 | 提交暂停并标出文件。比对或重新读取后可重新提交 |
| 远端新增提交，但本地跟踪引用仍是旧值 | 从真实远端探测发现领先。返回不提交，确认仅提交到本地后远端保持原来的提交 |
| 暂存后继续编辑，选择仅提交暂存区 | 进入提交的是既有暂存版本 |
| 无 AI 服务时点击生成，进入设置后点「返回 Git 提交」 | 原仓库、勾选和提交说明草稿恢复 |

## 保存冲突回归

| 场景 | 预期 |
| --- | --- |
| 普通文本同时保有草稿和外部磁盘改动 | 横幅、标签图标和状态栏可见。点击保存进入冲突弹框 |
| 选择取消或比对磁盘内容 | 磁盘字节与缓冲不变。比对显示磁盘和草稿两侧，关闭后可继续编辑 |
| 弹框出现后再次从外部改写文件，再点覆盖 | 拒绝本次覆盖并重新提示。确认覆盖新检测的版本后写入草稿 |
| 选择重新读取，或在读取期间继续输入 | 确认重读后显示磁盘版本。任务期间有新改动或读取失败时保留草稿 |
| 完整编辑文件和可保存 Office 文件遇冲突 | 两者可覆盖和重读。完整编辑可在大小限制内比对只读快照，保留文件原编码与行尾 |
| 关闭文件监听后制造冲突，或在全部保存、退出保存中制造冲突 | 手动比对和重读可用。批量流程停止，剩余草稿保留 |

## 打开方式、便携数据与项目栏回归

| 场景 | 预期 |
| --- | --- |
| 在测试 Windows 用户中用设置或脚本登记，包含空格和中文路径 | 「打开方式」识别 EditorX，经典右键可打开无后缀文件。已有默认应用继续生效。移动 EXE 后重新登记可使用新位置 |
| 将 EXE 放在普通空目录和名为 EditorX 的目录启动 | 前者创建 `EditorX/data`，后者直接使用 `data` |
| 仅同级旧 data 存在，内含真实会话、草稿及组件 | 首次启动发布新目录并恢复草稿，旧目录留作回退，缓存不复制 |
| 目标已有新数据、旧目录属于其他程序、迁移失败或显式配置数据目录 | 新数据优先，不合并；无识别条目的目录保持原样；失败使用旧目录；显式设置优先 |
| 在另一台测试电脑复制数据副本 | 模板和草稿可读取；项目与历史按绝对路径关联；AI 密钥重新输入；密码本使用主密码或迁移备份解锁 |
| 先添加内层项目再添加外层项目，点击展开、收起和准星 | 两个项目都展开到可读子目录，全部收起只显示根，准星重新展开并定位当前文件 |

首行登记和跨电脑迁移是手工验收项。自动化登记用例在私有 Windows 注册表键验证命令路径、扩展名和默认值保留。跨目录数据恢复用例使用本机临时目录。Windows 原生试用包另行验证真实启动迁移。

## 配置、版本历史与多仓库项目回归

- `TestSettingsJSONExportImport` 覆盖 JSON 导出、导入确认、无效备份版本，以及恢复默认配置的取消、确认和草稿保留。 `TestEditorDebugLogLimitAndClose` 覆盖默认关闭、1 MiB 上限、错误内容过滤及窗口关闭清理。
- `TestUpdateSettingsAndDiagnosticsControls` 覆盖展开更新说明、打开对应的 GitHub Release、复制／导出／清空日志。 `TestEditorReleaseHistoryPagination` 校验分页和草稿过滤。 `TestEditorCNBMirrorVerificationAndFallback` 校验镜像优先以及错误文件回退。
- `TestDBXDebugLogFormat` 覆盖剪贴板日志、打开扩展名不同的日志和真正的 Markdown。
- `TestMultipleProjectsThroughUIAndSession` 覆盖移除确认、取消保存、保存后关闭本项目标签和会话恢复。 `TestWorkspaceGitRepositoriesAndFileScope` 覆盖同一项目内的仓库发现、下拉切换和文件级暂存隔离。

## 早期开发版复测与证据

### 前端检查、导航与项目树

- `TestIDEFrontendLiveQuality` 使用带真实依赖的 Vite Vue 与 React 项目，覆盖未保存源码的类型和 ESLint 诊断、Vue 模板定位、Prettier 手动格式化与撤销、手动及自动保存格式化，以及格式化失败后保存原稿。复测使用 `EDITORX_FRONTEND_QUALITY_QA_DIR` 指向安装依赖的测试工作区，`EDITORX_FRONTEND_TOOLS` 指向语言服务组件。
- `TestProjectTreeOpenModeAndHiddenVisibility` 覆盖两种模式各自的默认打开方式、单击选中、设置覆盖、项目右键显示隐藏项，以及点号和 Windows 隐藏属性。图标查找由 `TestEditorFileAppearanceReusesIcons` 核对。
- `TestIDEMyBatisMapperNavigation` 使用隔离样本和 market Mapper 副本，额外包含 `target` 目录里的同名 XML，验证 Ctrl+T 只跳到源码映射。该用例与 `TestIDEJavaImplementationFromController` 都验证点击方法名会回到原行列。
- `TestIDEToolWindowsRetainStateAndEditorSpace` 覆盖四边入口、停靠移动、尺寸、滚动位置和收起。Maven 包装器用例在 900 × 560 的窗口核对构建任务和取消操作。运行记录在 `.dev/frontend-quality-qa`。

在源码目录用 PowerShell 7 执行。普通测试用例使用临时仓库和模拟服务。打开方式的自动化验证使用临时注册表项。

```powershell
. .\tools\dev-env.ps1
$editorxGo = Initialize-VivaDevEnvironment $PWD
& $editorxGo test -mod=vendor -tags editorx_public -count=1 -run 'Test(GitPanelUsesOpenedProjects|GitCommitChecks|GitCommitAIProfileSelection|ProjectGitShelveAndAmend|.*SaveConflict|WorkflowExternalChanges|DataLocation|LegacyDefault|DefaultDataLocation|EditorOpenWith|ProjectTreeToolbar)' ./internal/editor
.\dev.ps1 -Action build -PublicRelease -OutputDirectory '.dev/portable-project-qa/public'
$env:VIVA_EDITOR_TEST_EXE = Join-Path $PWD '.dev/portable-project-qa/public/EditorX.exe'
.\tools\native-smoke.ps1 -PublicRelease -TestName TestNativeEditorBackground
```

2026-11-27 当前工作树已完成各批专项及最新 EXE 的隔离运行。发布轮与本地开发轮分别保存在以下目录。

| 版本或批次 | 测试记录 |
| --- | --- |
| GitHub v0.41.0 | `.dev/release-0.41.0` 中的公开版、本地版、独立历史窗口、Office、打包 EXE 回归和 `published.json` |
| 项目限定 Git 和提交检查 | `.dev/git-freshness-qa/final-git-flow.log`、`native.log`。`targeted.log` 记录初次运行，其中项目选择用例在修正后已通过最终复测 |
| 保存冲突 | `.dev/save-conflict-qa/public-targeted.log`、`save-disk-conflict.png` |
| 打开方式、数据路径和项目栏 | `.dev/portable-project-qa/final.log`、`project-toolbar-expanded.png`。Windows 原生结果见 `.dev/portable-project-qa/native.log`，含实际启动迁移旧数据 |

交接复测记录位于 `.dev/portable-project-qa/handoff-targeted.log`。首次 Git 重读后提交用例超出原有 12 秒测试等待。随后按提交说明清空或任务结束判断完成，等待上限调整为 30 秒，单独复跑通过。复跑日志位于 `.dev/portable-project-qa/handoff-git-retry.log`。

该批本地试用版已覆盖专项与 Windows 原生启动迁移。下一次正式发布时，对最终候选重新运行公开版、本地版全量和相应原生检查，保存当次日志与发布校验清单。

## 独立 IDE 的 Java 与 Maven 回归

| 检查 | 验证内容 |
| --- | --- |
| `TestNativeIDEWindow`、`TestIDEJavaSettingsAndLazyUI`、`TestTextWindowLeavesIDEWorkspaceDormant` | 文本窗口独立运行，打开 IDE 和 Java 文件不启动 JVM。首次导航只按需建立原生源码索引 |
| `TestIDEJavaPositionUsesUTF16AndCompletionAppliesImports`、`TestIDEJavaDefinitionConsumesAsyncTarget` | UTF-16 定位、应用补全和 import 修改、异步跳转切换到目标标签 |
| `TestIDEJavaMarketMultiModule` | 用独立副本验证 Maven 多根导入、跨模块定义和引用、未保存缓冲的语义补全。IDE 界面另测 F12、Shift+F12 和选中补全写入 |
| `TestIDEJavaDebuggerHitsBreakpoint` | 附加隔离的 JDK 8 和 JDK 17 JVM，命中断点，读取局部变量，执行单步后继续 |
| `TestIDEBuildDiscoversAndRunsMavenWrapper` | 找到 Maven Wrapper，校验构建选项并启动任务 |

真实 Java 集成用例需要通过 `EDITORX_TEST_JDTLS`、`EDITORX_TEST_JAVA_HOME`、`EDITORX_TEST_PROJECT_JDK` 指定 JDT LS 目录和两个 JDK 目录。多模块用例另需 `EDITORX_TEST_MARKET` 指向项目副本，可通过 `EDITORX_TEST_MAVEN_SETTINGS` 指向含本地仓库配置的 Maven settings.xml。断点用例通过 `EDITORX_TEST_DEBUG_BUNDLE` 指定 Java Debug 插件 JAR。未提供运行环境时，全量测试会跳过相应真实集成用例。

本机测试日志、截图和五轮文本窗口对比数据位于 `.dev/java-ide-qa`。


## IDE 的 Python 与默认打开模式回归

- `TestIDEPythonInterpreterAndArguments` 检查虚拟环境优先级、完整参数边界及测试运行器。用 `EDITORX_TEST_PYTHON` 指定可用的 Python 3 解释器后，`TestIDEPythonRunsRealProject` 验证界面配置持久化、运行脚本、模块、unittest 和停止运行。
- `TestApplicationSettingsPersistFromMenu` 验证外观设置中的默认打开模式即时保存并可切回。打包 EXE 的 `TestNativeEditorBackground` 验证冷启动直接进入 IDE、现有窗口接收文件，以及 IDE 单独运行后保留独立的文本会话。

## 项目环境、Python 语义与独立窗口

- `TestIDEProjectToolsFollowSelectedWorkspace` 覆盖 Java、Python、混合项目的按钮显隐，并确保识别未启动语言服务。`TestIDEProjectOpenDialogAddsToCurrentWorkspace` 和原生 `TestNativeIDEWindow` 验证从打开项目时的窗口选择到独立工作区与关闭隔离。
- `TestIDEPythonVirtualEnvironmentLanguageAndDebug` 需要通过 `EDITORX_TEST_PYTHON_PROJECT` 指定隔离项目，包含可用的 `.venv`。通过 `EDITORX_TEST_PYTHON_DATA` 指定含 Pyright 和 debugpy 的应用数据目录。用例走真实补全、定义、跨文件引用、断点、局部变量、单步、继续。
- `TestIDEJavaImplementationFromController` 现在无需 JDK 或语言服务目录，从 Controller 的 Service 接口方法调用发出 Ctrl+T，使用原生索引打开实现类。

## 原生 Java 轻量 IDE 回归（2026-11-28）

- TestJavaSourceNavigationAndRoutes 覆盖跨模块 import、同名类型隔离、重载候选、增量缓存、未保存缓冲、删除源码，以及 Spring URL、HTTP 方法、路径变量查询。
- TestJavaSourceShortcutsDoNotStartJVM 覆盖 F12、真实 Ctrl+T、URL 面板及旧 JDT 配置不会启动 JVM。TestIDEJavaSettingsAndLazyUI 验证精简后的项目 JDK／Maven 设置。
- TestIDEBuildDiagnosticsClickableAndBounded 覆盖分块输出、中文／空格路径、Maven /D:/ 路径、Gradle/javac 路径、日志尾部淘汰后保留问题，以及点击定位行列。
- TestIDEBuildJobReapsOrphanOnSuccessFailureAndCancel 用真实后代进程检查成功、失败和取消后均被回收。Windows Job Object 在包装程序收到继续信号前建立。
- TestJavaSourceMarketIndex 用 EDITORX_TEST_NATIVE_MARKET 指向 .dev 内隔离副本，验证 6289 个 Java 文件的索引、跨模块 Feign 定义／实现及 Controller→Service 跳转。记录冷索引、增量刷新和保留堆内存。
- TestNativeJavaMarketWorkflow 对同一隔离副本执行真实 F12、Ctrl+T、URL 点击、目录搜索替换、撤销、保存和 UI 本地 Git 提交，提交仓库无远端。编辑阶段观测到的 JVM 子进程数为 0。随后离线 Maven 打包 market-center-user 聚合目标，common、proxy、core 三模块成功，故意插入不存在类型后验证真实编译错误行跳转，恢复文件并再次成功打包。所有观测到的构建 JVM 均退出。
- 工作流另需 EDITORX_TEST_PROJECT_JDK、EDITORX_TEST_MAVEN、EDITORX_TEST_MAVEN_SETTINGS、EDITORX_TEST_MAVEN_REPO。本轮采用 JDK 8、Maven 3.9.11、本机已有依赖仓库与离线模式，跳过运行测试，不启动业务服务。日志和截图保存在 .dev/native-java-qa，原始 本机业务项目 未修改。
- 上文 JDT LS 与 Java DAP 测试保留作历史后端兼容检查，需要显式提供旧测试环境；当前应用导航入口不再调用该后端。
本轮量测：6289 个 Java 文件、6899 个类型名，排除动态表达式后得到 4319 条静态映射；冷索引 1.865 秒，增量刷新 211 毫秒，GC 后索引保留堆增量 36.13 MiB（不是整个 IDE 进程内存）。五轮空白文本窗口启动中位数旧包 200 ms、新包 212 ms，空闲私有内存中位数分别为 109.82 MiB 和 109.76 MiB，均无子进程；新包首次一轮为 633 ms，其余为 183–213 ms。原生独立 IDE 测试窗口创建 125 ms、项目/文件就绪 145 ms，公开 EXE 的默认模式、会话隔离和退出检查通过。

试用包：.dev/native-java-qa/public/EditorX.exe，30,689,280 字节（较上一试用包增加 99,328 字节）；SHA-256 为 A364182F281DA26FA7FF85A56FA4167D0A0E072186CEF249F8CC51E3218FCB56。本轮没有发布版本。
公开版全量回归通过（333.130 秒），本地 IDE／Python／编辑／Git 相关回归通过（19.950 秒）。最终引用过滤专项通过。隔离 market 副本及其中的测试 Git 仓库、Maven 产物已清理，复测时需重新复制源码；验证日志、截图和试用包继续保留。

## 原生 Java 泛型、继承与 Lombok 回归（2026-11-28）

- TestJavaSourceGenericsInheritanceAndLombok 的 43 个表达式同时检查 F12、Ctrl+T，并检查链式补全。范围包括类型参数与上界、显式泛型调用、数组、List／Map／Optional／Iterator、泛型方法返回值、多层继承替换、具体实现筛选、super，以及 Data／Value／Getter／Setter／Accessors／Builder。反例检查禁用或 private 访问器、final／static 字段、boolean 与 Boolean 命名、非 Lombok 的 Value；手写访问器和嵌套 builder 方法优先。
- TestJavaSourceOverloadsAndUnknownArguments 根据 String 与 int 实参分别命中对应重载，未知表达式保留两个候选。已有导航、缓存、URL、快捷键、旧 JDT 配置不启动 JVM 等检查同时通过。
- TestJavaSourceMarketGenericsAccuracy 使用 本机业务项目 的源码隔离副本。仅复制 Java、pom.xml、lombok.config；不运行 Maven、业务测试或服务，不连接数据库，原始目录未修改。
- 实际调用覆盖 UserPromoterService、ConfigBossService／ConfigNewService、WithdrawService、GoodsGroupRelServiceTest、VerifyPartnerProcessor、AccountTask。RObj<T>、RList<T> 与集合链式 getter、super、跨模块 Lombok builder 共 12 个调用点，F12 与 Ctrl+T 合计 24/24 命中唯一预期文件和行列；另外从实际界面发送 F12／Ctrl+T，光标准确落在 UserPromoter.promoterName 字段。
- 冷索引期间每 50 ms 采样一次后代进程，34 次采样及各次导航后均无 java.exe／javaw.exe。生产导航没有 startJavaLanguageServer 调用；旧后端仅保留显式测试入口。
- 同一份 6289 个 Java 文件的 A/B 记录：上一版冷索引 1.579 秒、热刷新 126 ms、GC 后保留堆增量 36.27 MiB；本版冷索引 1.744 秒、热刷新 158 ms、保留堆增量 64.47 MiB。新增 Lombok 方法与类型信息约增加 28.2 MiB，路径共享已把本轮最初的 78 MiB 降到约 64 MiB。这是索引的堆增量，不是整个 IDE 进程内存。已有索引下 24 次解析查询 P95 约 0.55 ms，不包含磁盘刷新和界面绘制。
- 新旧公开 EXE 交替运行五轮空白文本窗口：启动中位数 231 → 200 ms；空闲进程私有内存中位数 109.85 → 109.75 MiB；均无子进程。存在运行波动，不据此声称显著提速；没有观察到文本模式资源回退。原生 IDE 窗口创建 121 ms、项目与文件就绪 142 ms。
- 公开版试用 EXE：.dev/native-generics-qa/public/EditorX.exe，30,772,736 字节，比上一原生索引试用包增加 83,456 字节；SHA-256：5D6A8E7EEBFC9168DBD4D89780210D421D4AB09889DB151D271CF0BAAE2D7829。本轮未发布。
- 日志、A/B 启动脚本及源码隔离副本保留在 .dev/native-generics-qa；专项日志 targeted.log，原生窗口日志 native-ide.log、native-public-exe.log，启动资源数据 startup-comparison.json。原生窗口、默认打开模式、会话隔离及正常退出检查已通过。
- 本轮最终公开版全量回归通过（internal/editor 408.032 秒），Viva 组件和 Windows 平台测试同时通过。专项回归通过（4.783 秒），未启用旧 JDT／Java DAP 及 Maven 集成测试环境。

## 原生 Java lambda、SuperBuilder、Singular 与索引内存（2026-11-28）

- TestJavaSourceLambdaNavigation 覆盖 29 个表达式，包括集合与 Stream 的 forEach／filter／map／flatMap、Optional、Map 双参数回调、Collectors、显式类型参数、普通函数式接口、源码单抽象方法接口、简单方法引用、嵌套回调、块返回、未完整输入时的补全与作用域反例。每个有效调用检查 F12、Ctrl+T 的精确目标及补全；未知类型与混合返回不会冒充已知类型。
- TestJavaSourceSuperBuilderAndSingular 覆盖 21 个表达式，包括抽象泛型父类、三层继承、toBuilder、List／Set／Map 添加与清空、显式 singular 名称、setterPrefix 和无效签名反例。TestJavaSourceSuperBuilderIncrementalParent 验证父类未保存修改后复用子类缓存，旧索引仍可使用，新增索引不残留旧字段。TestJavaSourceCompactUnicodeLocation 验证紧凑位置的中文 UTF-16 范围。
- 延续 .dev/native-generics-qa/market 的隔离源码副本，原 本机业务项目 未修改。TestJavaSourceMarketGenericsAccuracy 在原有 12 个真实调用点基础上增加 8 个真实 lambda 调用点，20 个调用点的 F12／Ctrl+T 合计 40/40 准确命中唯一预期文件及行列。
- market 副本中未发现 SuperBuilder、Singular 注解，因此另建临时跨模块 Envelope<T> → UserEnvelope 样例，泛型参数引用 market 的真实 UserAuthInfo。继承 builder、Singular、构建结果集合与 lambda 串联后的 8/8 次定位通过；这些是补充样例，不计入真实 market 调用点。临时样例由测试自动清理，不修改隔离市场源码。
- 无 JVM：冷索引期间每 50 ms 检查后代进程，共 40 次采样，所有导航和补充样例完成后也检查 Java 子进程，均为 0；界面 F12／Ctrl+T 精确定位检查通过。未启用 JDT、Java DAP、Maven 或业务服务。
- 内存优化前针对同一份 6289 个 Java 文件重新量测：冷索引 1.733 秒，GC 后保留堆增量 64.50 MiB。优化后冷索引 2.009 秒、热刷新 125 ms、保留堆增量 43.36 MiB，减少约 21.14 MiB（32.8%）。40 次纯解析导航 P95 约 0.57 ms，不含磁盘刷新及界面绘制。冷索引略有增加；保留堆是索引增量，不是整个 IDE 的进程内存。
- 堆分析定位到声明切片预留容量和重复位置结构。方法 count/cap 从 93437/128752 收紧到 93437/93437，方法结构从 184 降到 144 字节；变量结构从 104 降到 72 字节。字段与方法按文件共享 URI 和名称；lambda 类型只在查询期间存在。堆分析和前后记录位于 .dev/native-lambda-qa/before.heap、after.heap、before.log、after.log。
- 新旧公开 EXE 五轮交替测量文本窗口：启动中位数 180 → 182 ms，空闲私有内存中位数 109.57 → 109.99 MiB，均无子进程；本版首轮 639 ms，第四轮 400 ms，其他三轮 168–182 ms，单次启动存在波动。原生 IDE 窗口创建 107 ms、项目／文件就绪 127 ms。公开 EXE 入口、默认模式、会话隔离和正常退出检查通过。
- 试用包为 .dev/native-lambda-qa/public/EditorX.exe，30,814,208 字节，较上一版增加 41,472 字节；SHA-256：D74067DF68392CE8EB41CCD7A7D9D978DC9639C11D6CEFF3AD42211FD1D94F8D。未发布。专项回归通过（5.437 秒），结果与启动对照位于同目录的 targeted.log、market.log、startup-comparison.json、native-ide.log、native-public-exe.log。
- 最终公开版全量回归通过（internal/editor 394.641 秒），Viva 组件与 Windows 平台测试通过；日志为 .dev/native-lambda-qa/test-public.log。旧 JDT／Java DAP、Maven 及需显式启用的其他集成用例未运行；本轮所需原生窗口测试已独立执行通过。

## IDE 语言服务资源回归（2026-11-29）

- TestFrontendDiagnosticResourceProfile 使用 EDITORX_FRONTEND_QUALITY_QA_DIR 指向已安装依赖的 Vue／React 测试工作区，EDITORX_FRONTEND_TOOLS 指向前端工具目录。EDITORX_RESOURCE_PROFILE 取 editor、vue 或 react，分别采样普通 EditorX 或 IDE 进程树。
- 每个项目测三次冷启动，在未保存缓冲区注入同一类型错误和 ESLint 规则错误。记下编辑至报错时间，以及每 50 ms 采样的私有字节峰值。另用 EDITORX_RESOURCE_IDLE=1 各测一次实际退出时间。不同子进程的峰值发生在不同时间，进程树峰值取同一采样时刻之和。
- Vue 旧版／新版峰值中位数 403.6／339.1 MiB，类型错误 2586／2465 ms，ESLint 1990／2018 ms，实际释放 45.40／25.42 秒。
- React 旧版／新版峰值中位数 355.7／292.4 MiB，类型错误 2213／2060 ms，ESLint 1949／1764 ms，实际释放 45.38／25.42 秒。两者释放后进程树均只剩约 71 MiB 的测试主进程。
- TestIDEFrontendLiveQuality 验证 Vue 模板报错、React 类型错误、ESLint、报错定位、格式化，以及从实时检查切换到交互语言服务时旧进程退出。TestIDEPythonVirtualEnvironmentLanguageAndDebug 验证虚拟环境补全、引用、调试、空闲释放后的重新启动与关闭最后一个源码标签后的进程退出。
- TestIDEJavaMarketIndexIdleRelease 使用 market 隔离副本验证 6289 个 Java 文件的索引释放后 GC 保留堆从 51.05 MiB 降至 7.76 MiB。从 14.76 MiB 磁盘索引恢复耗时 231 ms，未启动 JVM。TestJavaSourceMarketGenericsAccuracy 的真实 F12／Ctrl+T 定位仍为 40/40。
- 普通 EditorX 在 Windows 隔离桌面交替启动公开版 EXE 各五次，空闲私有内存中位数为旧版 109.47 MiB、新版 109.41 MiB。两版均无子进程，启动中位数为 181／168 ms。原生 IDE 窗口冒烟测试通过。
- 资源采样原始记录位于 .dev/language-resources-qa/before.log 和 after.log，公开 EXE 启动对照位于同目录 startup-comparison.json。
- 公开版试用包位于 .dev/language-resources-qa/public/EditorX.exe，32,009,728 字节，SHA-256 为 CDCA2FE31CAA801E792C2960ED0EB94191AC77BCDE4563FCC5BC97B84F44FE6D。
- 公开版全量回归通过（internal/editor 330.413 秒），日志位于 .dev/language-resources-qa/full-public.log。

## IDE 工具栏、自动保存与索引管理（2026-11-29）

- 项目树样例覆盖 src、main、test、java、resources、target 单独呈现，普通单链目录仍可合并。保留合并目录的上下级右键创建、重命名、删除验证。
- 侧栏样例验证底部工具入口移至左侧下段，底边和左侧工具栏可悬停显示，左侧触发时右侧仍隐藏。隐藏态悬停不改变编辑区尺寸。透明度滑条可用鼠标或键盘调整，并保存到对应模式设置。
- IDE 保存样例覆盖已有保存任务时立即退出、最新修改写盘、写入冲突保持窗口与草稿、外部连续写入后自动刷新并生成一份可恢复历史。Windows 原生窗口验证了实际关闭后磁盘文件的内容，额外验证了只剩一个 IDE 窗口时从整个应用退出的路径。
- Java 项目索引概览与二级页验证当前或最近项目和其他索引分组，按组清理，不影响源文件。
- 深浅色界面和公开版试用包位于 .dev/workbench-polish-qa。EditorX.exe 为 32,057,856 字节，SHA-256 为 4F3D2AC4379FEECFB7AF87BD7CBF84E2133556BCA7E9542CF9234AE441935601。
- 公开版全量回归中，旧 Git 用例仍等待手动重读，其他已运行用例通过。该用例已按外部自动刷新行为更新并单独通过。全量和专项日志为 final-public.jsonl、git-preflight.log。
