package gui

import (
	"fmt"
	"strings"

	"pzmodtools/internal/uilang"
	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

// Page renders the entire PZModTools desktop interface.
func (m *Model) Page() {
	if m.autoSync && !m.initialSyncStarted {
		m.initialSyncStarted = true
		m.StartSyncCheck("", false)
	}
	if m.darkMode != m.lastDark {
		m.lastDark = m.darkMode
		if m.darkMode {
			m.theme = ui.DarkTheme()
		} else {
			m.theme = ui.LightTheme()
		}
		if p := ui.CurrentPage(); p != nil {
			p.MarkThemeStale()
		} else if m.page != nil {
			m.page.MarkThemeStale()
		}
	}
	t := m.theme

	if ui.Shortcut(ui.Primary, "s") && m.activeView == viewEditor && m.selectedItem() != nil {
		m.saveCurrent()
	}

	ui.Column().Fill().Background(t.Background).Children(func() {
		m.renderTopBar(t)
		ui.Divider()
		m.renderNavBar(t)
		ui.Divider()
		if m.activeView == viewUploads {
			m.renderUploadPage(t)
		} else {
			ui.Row().Grow(1).FillWidth().Children(func() {
				m.renderSidebar(t)
				ui.Divider()
				m.renderDetail(t)
			})
		}
	})

	m.renderNewModModal(t)
	m.renderPreviewModal(t)
	m.renderConfirmModal(t)
	m.renderBatchConfirmModal(t)
	ui.Toasts(&m.toaster)
}

func (m *Model) renderNavBar(t ui.Theme) {
	ui.Row().FillWidth().PadX(16).PadY(8).Gap(8).Items(ui.Center).Background(t.Card).Children(func() {
		editorVariant := ui.ButtonDefault
		if m.activeView == viewEditor {
			editorVariant = ui.ButtonPrimary
		}
		if ui.Button(m.tr("Mod 编辑", "Mod Editor")).Variant(editorVariant).Clicked() {
			m.activeView = viewEditor
		}

		uploadsVariant := ui.ButtonDefault
		if m.activeView == viewUploads {
			uploadsVariant = ui.ButtonPrimary
		}
		if ui.Button(m.tr("批量上传与进度", "Batch & Uploads")).Variant(uploadsVariant).Clicked() {
			m.activeView = viewUploads
		}
		if m.cachedQueue.navBadge != "" {
			ui.Badge(m.cachedQueue.navBadge).Variant(m.cachedQueue.navBadgeVariant)
		}

		ui.Spacer().Grow(1)
		if m.cachedQueue.navStatusText != "" {
			ui.Text(m.cachedQueue.navStatusText).FontSize(t.Metrics.FontSizeS).Muted()
		}
	})
}

func (m *Model) renderTopBar(t ui.Theme) {
	ui.Row().FillWidth().PadX(16).PadY(12).Gap(10).Items(ui.Center).Background(t.Card).Children(func() {
		ui.Column().Gap(4).Grow(1).Children(func() {
			ui.Text("PZModTools").FontSize(18).Weight(ui.WeightBold).Color(t.Foreground)
			ui.Text(m.workshopDir).FontSize(t.Metrics.FontSizeS).Muted()
		})
		if ui.Button(m.tr("新建 Mod", "New Mod")).Variant(ui.ButtonPrimary).Clicked() {
			m.showNewModal = true
		}
		if ui.Button(m.tr("核对工坊版本", "Check Sync")).Variant(ui.ButtonDefault).Disabled(m.syncing).Clicked() {
			m.StartSyncCheck("", true)
		}
		if ui.Button(m.tr("刷新", "Refresh")).Variant(ui.ButtonDefault).Clicked() {
			m.refresh("")
		}
		langBtnLabel := "EN"
		if m.uiLang == uilang.EN {
			langBtnLabel = "中文"
		}
		if ui.Button(langBtnLabel).Variant(ui.ButtonDefault).Clicked() {
			m.toggleUILang(true)
		}
		ui.Row().Shrink(0).PadX(8).Items(ui.Center).Children(func() {
			ui.Switch(&m.darkMode, m.tr("深色模式", "Dark Mode"))
		})
	})
}

func (m *Model) renderSidebar(t ui.Theme) {
	ui.Column().Width(272).Shrink(0).FillHeight().Background(t.Card).Pad(12).Gap(8).Children(func() {
		ui.TextField(&m.searchQuery, m.tr("搜索 Mod", "Search Mods"), m.tr("输入名称或 ID...", "Filter by name or ID...")).FillWidth()
		ui.Divider()

		query := strings.ToLower(strings.TrimSpace(m.searchQuery))
		ui.Scroll().Grow(1).FillWidth().Scrollbars().Children(func() {
			ui.Column().FillWidth().Gap(4).Children(func() {
				shown := 0
				for i, it := range m.items {
					if query != "" &&
						!strings.Contains(strings.ToLower(it.FolderName), query) &&
						!strings.Contains(strings.ToLower(it.Title), query) &&
						!strings.Contains(strings.ToLower(it.ID), query) {
						continue
					}
					shown++
					m.renderModListItem(t, i, it)
				}
				if shown == 0 {
					ui.Column().FillWidth().Pad(16).Items(ui.Center).Children(func() {
						ui.Text(m.tr("无匹配 Mod", "No matching mods")).FontSize(t.Metrics.FontSizeS).Muted()
					})
				}
			})
		})
	})
}

func (m *Model) renderModListItem(t ui.Theme, idx int, it *workshop.Item) {
	ui.KeyInt(idx)
	selected := idx == m.selectedIdx
	rep := m.reports[it.FolderPath]
	valid := rep != nil && rep.Valid()

	bg := t.Card
	if selected {
		bg = t.Accent
	}
	borderColor := t.Border
	if selected {
		borderColor = t.Primary
	}

	row := ui.Row().
		FillWidth().
		Pad(8).
		Gap(8).
		Items(ui.Center).
		Radius(t.Metrics.RadiusControl).
		Background(bg).
		Border(1, borderColor).
		Hit(ui.ID(), it.FolderName)

	row.Children(func() {
		ui.Column().Grow(1).Gap(4).Children(func() {
			ui.Text(it.FolderName).FontSize(t.Metrics.FontSizeM).Weight(ui.WeightMedium).Color(t.Foreground)
			info, ok := m.cachedSidebarSync[it.FolderPath]
			sub := it.ID
			if sub == "" {
				sub = m.tr("未发布", "Unpublished")
			}
			var subColor = t.MutedForeground
			if ok {
				sub = info.sub
				switch info.status {
				case workshop.SyncUpToDate:
					subColor = t.Success
				case workshop.SyncOutOfSync, workshop.SyncCacheStale:
					subColor = t.WarningColor()
				case workshop.SyncLikelySynced:
					subColor = t.InfoColor()
				}
			}
			ui.Text(sub).FontSize(t.Metrics.FontSizeS).Color(subColor)
		})
		if valid {
			ui.Badge("OK").Variant(ui.ButtonSuccess)
		} else {
			ui.Badge("ERR").Variant(ui.ButtonDanger)
		}
	})

	if row.Clicked() {
		m.selectIndex(idx, false)
	}
}

func syncBadgeVariant(status workshop.SyncStatus) ui.ButtonVariant {
	switch status {
	case workshop.SyncUpToDate:
		return ui.ButtonSuccess
	case workshop.SyncOutOfSync, workshop.SyncCacheStale:
		return ui.ButtonWarning
	case workshop.SyncLikelySynced:
		return ui.ButtonInfo
	default:
		return ui.ButtonDefault
	}
}

func (m *Model) renderSyncCard(t ui.Theme, it *workshop.Item) {
	ui.Column().FillWidth().Pad(16).Gap(8).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(m.tr("在线与本地版本核对", "Online vs Local Sync")).FontSize(15).Weight(ui.WeightSemibold).Grow(1)
			if m.cachedSyncBadge != "" {
				ui.Badge(m.cachedSyncBadge).Variant(syncBadgeVariant(m.cachedSyncStatus))
			}
			if ui.Button(m.tr("重新核对", "Recheck")).Variant(ui.ButtonDefault).Disabled(m.syncing).Clicked() {
				m.StartSyncCheck(it.FolderPath, true)
			}
		})
		if m.cachedSyncSummary != "" {
			summaryColor := t.Foreground
			switch m.cachedSyncStatus {
			case workshop.SyncUpToDate:
				summaryColor = t.Success
			case workshop.SyncOutOfSync, workshop.SyncCacheStale:
				summaryColor = t.WarningColor()
			case workshop.SyncUnverified:
				summaryColor = t.MutedForeground
			}
			ui.Wrap(m.cachedSyncSummary).FontSize(t.Metrics.FontSizeS).Color(summaryColor)
		}
		if m.cachedSyncMeta != "" {
			ui.Wrap(m.cachedSyncMeta).FontSize(t.Metrics.FontSizeS).Muted()
		}
		if m.cachedSyncMetaDiff != "" {
			ui.Wrap(m.tr("元数据差异: ", "Metadata diff: ") + m.cachedSyncMetaDiff).FontSize(t.Metrics.FontSizeS).Color(t.WarningColor())
		}
		if len(m.cachedSyncDiffs) > 0 {
			ui.Column().FillWidth().Pad(12).Gap(4).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
				for _, line := range m.cachedSyncDiffs {
					c := t.Foreground
					switch line.kind {
					case '+':
						c = t.Success
					case '~':
						c = t.WarningColor()
					case '-':
						c = t.Danger
					}
					ui.Wrap(line.text).FontSize(t.Metrics.FontSizeS).Color(c)
				}
				if m.cachedSyncMoreText != "" {
					ui.Wrap(m.cachedSyncMoreText).FontSize(t.Metrics.FontSizeS).Muted()
				}
			})
		}
		if m.cachedSyncNote != "" {
			ui.Wrap(m.cachedSyncNote).FontSize(t.Metrics.FontSizeS).Muted()
		}
	})
}

func (m *Model) renderDetail(t ui.Theme) {
	it := m.selectedItem()
	if it == nil {
		ui.Column().Grow(1).FillHeight().Center().Gap(12).Children(func() {
			ui.Text(m.tr("尚未选择任何 Mod", "No Mod Selected")).FontSize(16).Weight(ui.WeightMedium)
			ui.Text(m.tr("从左侧列表选择 Mod，或点击右上角“新建 Mod”创建 Build 42 工程。", "Select a mod on the left, or click \"New Mod\" to scaffold a Build 42 project.")).FontSize(t.Metrics.FontSizeS).Muted()
		})
		return
	}
	rep := m.selectedReport()

	ui.Column().Grow(1).FillHeight().Children(func() {
		// Sticky Header card with primary Save / Upload actions always visible.
		ui.Row().FillWidth().PadX(24).PadY(12).Gap(12).Items(ui.Center).Background(t.Card).Children(func() {
			ui.Column().Grow(1).Gap(4).Children(func() {
				ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(it.FolderName).FontSize(18).Weight(ui.WeightBold).Color(t.Foreground)
					if rep != nil && rep.Valid() {
						ui.Badge(m.tr("校验通过", "Valid")).Variant(ui.ButtonSuccess)
					} else {
						count := 0
						if rep != nil {
							count = len(rep.Issues)
						}
						ui.Badge(m.tr(fmt.Sprintf("%d 个问题", count), fmt.Sprintf("%d issue(s)", count))).Variant(ui.ButtonDanger)
					}
					if m.cachedSyncBadge != "" {
						ui.Badge(m.cachedSyncBadge).Variant(syncBadgeVariant(m.cachedSyncStatus))
					}
					if id := strings.TrimSpace(m.editID); workshop.IsValidSteamID(id) {
						if ui.Button(m.tr("打开工坊页", "Open Workshop Page")).Variant(ui.ButtonLink).Clicked() {
							m.openWorkshopURL("https://steamcommunity.com/sharedfiles/filedetails/?id=" + id)
						}
					}
				})
				ui.Wrap(it.FolderPath).FontSize(t.Metrics.FontSizeS).Muted()
			})
			ui.Row().Gap(8).Items(ui.Center).Shrink(0).Children(func() {
				if ui.Button(m.tr("保存 workshop.txt", "Save workshop.txt")).Variant(ui.ButtonSecondary).Clicked() {
					m.saveCurrent()
				}
				alreadyQueued := m.isFolderActiveInQueue(it.FolderPath)
				btnLabel := m.tr("更新并上传到创意工坊", "Update & Upload to Workshop")
				if alreadyQueued {
					btnLabel = m.tr("已在上传队列中", "Already in Queue")
				} else if m.uploading {
					btnLabel = m.tr("加入上传队列", "Add to Upload Queue")
				} else if strings.TrimSpace(m.editID) == "" {
					btnLabel = m.tr("新建并上传到创意工坊", "Create & Upload to Workshop")
				}
				if ui.Button(btnLabel).Variant(ui.ButtonPrimary).Disabled(alreadyQueued).Clicked() {
					m.openConfirmUpload()
				}
			})
		})
		ui.Divider()

		ui.Scroll().Grow(1).FillWidth().Scrollbars().Children(func() {
			ui.Column().FillWidth().Pad(24).Gap(16).Children(func() {
				m.renderSyncCard(t, it)

				// Metadata card
				ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Text(m.tr("元数据配置 (workshop.txt + workshop_i18n.json)", "Metadata (workshop.txt + workshop_i18n.json)")).FontSize(15).Weight(ui.WeightSemibold)

					// Multi-language toolbar
					ui.Column().FillWidth().Pad(12).Gap(8).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
						ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Text(m.tr("主语言 (workshop.txt):", "Primary (workshop.txt):")).FontSize(t.Metrics.FontSizeS).Muted()
							prevDef := m.editDefaultLang
							ui.Combobox(&m.editDefaultLang, m.steamLangCodes, workshop.SteamLanguageLabel, m.tr("主语言", "Primary Language"))
							if m.editDefaultLang != prevDef {
								m.i18nDirty = true
								if m.editActiveLang == m.editDefaultLang {
									m.editActiveLang = ""
								}
								m.rebuildDerivedCache()
							}
							ui.Text(m.tr("添加翻译:", "Add language:")).FontSize(t.Metrics.FontSizeS).Muted()
							ui.Combobox(&m.editAddLang, m.steamLangCodes, workshop.SteamLanguageLabel, m.tr("添加语言", "Add Language"))
							if ui.Button(m.tr("添加语言", "Add")).Variant(ui.ButtonDefault).Clicked() {
								m.addTranslationLang(m.editAddLang)
							}
							if m.editActiveLang != "" {
								if ui.Button(m.tr("移除该语言", "Remove")).Variant(ui.ButtonDanger).Clicked() {
									m.removeActiveTranslation()
								}
							}
						})
						ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							defVariant := ui.ButtonDefault
							if m.editActiveLang == "" {
								defVariant = ui.ButtonPrimary
							}
							if ui.Button(m.tr("默认 (", "Primary (") + m.editDefaultLang + ")").Variant(defVariant).Clicked() {
								m.switchActiveLang("")
							}
							for i, lang := range m.cachedExtraLangs {
								ui.KeyInt(i)
								v := ui.ButtonDefault
								if m.editActiveLang == lang {
									v = ui.ButtonPrimary
								}
								if ui.Button(lang).Variant(v).Clicked() {
									m.switchActiveLang(lang)
								}
							}
						})
					})

					ui.Row().FillWidth().Gap(12).Children(func() {
						ui.Column().Grow(1).Gap(4).Children(func() {
							titleCountColor := t.MutedForeground
							if m.cachedTitleOverLimit {
								titleCountColor = t.Danger
							}
							if m.editActiveLang == "" {
								ui.Row().FillWidth().Items(ui.Center).Children(func() {
									ui.Text(m.tr("标题 (title)", "Title")).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
									ui.Text(m.cachedTitleBytesText).FontSize(t.Metrics.FontSizeS).Color(titleCountColor)
								})
								prev := m.editTitle
								ui.TextField(&m.editTitle, m.tr("标题", "Title"), m.tr("Mod 显示标题", "Workshop display title")).FillWidth()
								if m.editTitle != prev {
									m.dirty = true
									m.rebuildDerivedCache()
								}
							} else {
								ui.Row().FillWidth().Items(ui.Center).Children(func() {
									ui.Text(m.tr("标题 ("+m.editActiveLang+"，留空回退默认)", "Title ("+m.editActiveLang+", blank falls back to primary)")).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
									ui.Text(m.cachedTitleBytesText).FontSize(t.Metrics.FontSizeS).Color(titleCountColor)
								})
								prev := m.editLangTitle
								ui.TextField(&m.editLangTitle, m.tr("多语言标题", "Localized Title"), m.tr("留空则沿用主语言标题", "Leave blank to reuse primary title")).FillWidth()
								if m.editLangTitle != prev {
									m.i18nDirty = true
									m.flushActiveTranslation()
									m.rebuildDerivedCache()
								}
							}
						})
						ui.Column().Width(220).Gap(4).Children(func() {
							ui.Text(m.tr("Workshop ID（留空则新建）", "Workshop ID (blank = new)")).FontSize(t.Metrics.FontSizeS).Muted()
							prev := m.editID
							ui.TextField(&m.editID, "Workshop ID", m.tr("纯数字或留空", "Digits only or blank")).FillWidth()
							if m.editID != prev {
								m.dirty = true
								m.rebuildDerivedCache()
							}
						})
					})

					ui.Column().FillWidth().Gap(4).Children(func() {
						ui.Text(m.tr("可见性 (visibility)", "Visibility")).FontSize(t.Metrics.FontSizeS).Muted()
						prevVis := m.editVisibilityIdx
						indices := []int{0, 1, 2, 3}
						ui.Choice(&m.editVisibilityIdx, indices, func(i int) string {
							return m.visLabel(workshop.IntToVisibility(i))
						})
						if m.editVisibilityIdx != prevVis {
							m.dirty = true
						}
					})

					// Preview image section
					ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
						if m.cachedPreviewBitmap.Width > 0 {
							ui.Image(m.cachedPreviewBitmap).
								Width(96).
								Height(96).
								Shrink(0).
								Radius(t.Metrics.RadiusControl).
								Border(1, t.Border).
								Hit(ui.ID(), m.tr("Mod 预览图", "Mod preview image"))
						} else {
							ui.Column().
								Width(96).
								Height(96).
								Shrink(0).
								Center().
								Background(t.Muted).
								Border(1, t.Border).
								Radius(t.Metrics.RadiusControl).
								Children(func() {
									ui.Text(m.tr("无预览图", "No Preview")).FontSize(t.Metrics.FontSizeS).Muted()
								})
						}
						ui.Column().Grow(1).Gap(6).Children(func() {
							ui.Text(m.tr("封面预览图 (preview.png)", "Cover Preview (preview.png)")).FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium)
							previewText := m.tr("preview.png 未就绪", "preview.png missing")
							if rep != nil && rep.PreviewWidth > 0 {
								previewText = fmt.Sprintf("preview.png: %dx%d (%d KB)", rep.PreviewWidth, rep.PreviewHeight, (rep.PreviewBytes+1023)/1024)
							}
							ui.Text(previewText).FontSize(t.Metrics.FontSizeS).Muted()
							ui.Flow().FillWidth().Gap(8).Children(func() {
								if ui.Button(m.tr("生成默认预览图", "Generate Default Preview")).Variant(ui.ButtonDefault).Clicked() {
									m.generateDefaultPreview()
								}
								if ui.Button(m.tr("导入预览图", "Import Preview")).Variant(ui.ButtonDefault).Clicked() {
									m.showPreviewModal = true
								}
							})
						})
					})

					ui.Column().FillWidth().Gap(4).Children(func() {
						descCountColor := t.MutedForeground
						if m.cachedDescOverLimit {
							descCountColor = t.Danger
						}
						if m.editActiveLang == "" {
							ui.Row().FillWidth().Items(ui.Center).Children(func() {
								ui.Text(m.tr("简介 (description)", "Description")).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
								ui.Text(m.cachedDescBytesText).FontSize(t.Metrics.FontSizeS).Color(descCountColor)
							})
							prevDesc := m.editDesc
							ui.TextArea(&m.editDesc, m.tr("简介", "Description"), m.tr("支持多行简介与 Steam BBCode...", "Supports multi-line text and Steam BBCode..."), ui.ShowScrollbar()).FillWidth().Height(120)
							if m.editDesc != prevDesc {
								m.dirty = true
								m.rebuildDerivedCache()
							}
						} else {
							ui.Row().FillWidth().Items(ui.Center).Children(func() {
								ui.Text(m.tr("简介 ("+m.editActiveLang+"，留空回退默认)", "Description ("+m.editActiveLang+", blank falls back to primary)")).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
								ui.Text(m.cachedDescBytesText).FontSize(t.Metrics.FontSizeS).Color(descCountColor)
							})
							prevDesc := m.editLangDesc
							ui.TextArea(&m.editLangDesc, m.tr("多语言简介", "Localized Description"), m.tr("留空则沿用主语言简介...", "Leave blank to reuse primary description..."), ui.ShowScrollbar()).FillWidth().Height(120)
							if m.editLangDesc != prevDesc {
								m.i18nDirty = true
								m.flushActiveTranslation()
								m.rebuildDerivedCache()
							}
						}
					})

					ui.Column().FillWidth().Pad(12).Gap(8).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
						ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Text(m.tr("提交描述预览（Steam BBCode 渲染 + 自动附加 ID）", "Submit Description Preview (Steam BBCode + Appended IDs)")).FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium).Muted().Grow(1)
							ui.Checkbox(&m.previewShowRaw, m.tr("查看源码", "Raw Source"))
						})
						if m.cachedBBCodeWarn != "" {
							ui.Wrap(m.cachedBBCodeWarn).FontSize(t.Metrics.FontSizeS).Color(t.WarningColor())
						}
						if m.previewShowRaw {
							ui.Wrap(m.cachedPreviewDesc).FontSize(t.Metrics.FontSizeS).Color(t.Foreground)
						} else {
							uimarkdown.View(m.tr("提交描述预览", "Submit Description Preview"), &m.previewMD).FillWidth()
						}
					})
				})

				// Tags card
				ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Text(m.tr("标签 (tags)", "Tags")).FontSize(15).Weight(ui.WeightSemibold)
					ui.Flow().FillWidth().Gap(8).Children(func() {
						for i, tag := range m.allowedTags {
							ui.KeyInt(i)
							prev := m.editTags[i]
							ui.Checkbox(&m.editTags[i], tag)
							if m.editTags[i] != prev {
								m.dirty = true
								m.rebuildDerivedCache()
							}
						}
					})
				})

				// Validation card
				ui.Column().FillWidth().Pad(16).Gap(8).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Children(func() {
						ui.Text(m.tr("内容校验结果", "Validation Results")).FontSize(15).Weight(ui.WeightSemibold).Grow(1)
						if ui.Button(m.tr("重新校验", "Revalidate")).Variant(ui.ButtonDefault).Clicked() {
							m.revalidateCurrent()
						}
					})
					if len(m.cachedIssueLines) == 0 {
						ui.Text(m.tr("所有原版 SteamWorkshopItem 校验规则均已通过。", "All SteamWorkshopItem validation rules and UTF-8 byte limits passed.")).FontSize(t.Metrics.FontSizeS).Color(t.Success)
					} else {
						for _, line := range m.cachedIssueLines {
							ui.Wrap(line).FontSize(t.Metrics.FontSizeS).Color(t.Danger)
						}
					}
				})

				m.renderFilterCard(t)

				// Publish card
				ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Text(m.tr("发布状态与更新日志", "Publish Status & Change Note")).FontSize(15).Weight(ui.WeightSemibold)
					ui.TextField(&m.editChangeNote, m.tr("更新日志 (Change Note)", "Change Note"), m.tr("本次更新内容说明（可选）", "Optional update notes")).FillWidth()

					if m.uploading {
						frac := float32(0)
						if m.uploadTotal > 0 {
							frac = float32(m.uploadProcessed) / float32(m.uploadTotal)
						}
						ui.Column().FillWidth().Gap(4).Children(func() {
							ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
								statusText := m.uploadStatus
								if m.uploadingFolder != "" {
									statusText = "[" + m.uploadingFolder + "] " + statusText
								}
								ui.Text(statusText).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
								if ui.Button(m.tr("查看上传队列页", "Open Upload Queue")).Variant(ui.ButtonDefault).Clicked() {
									m.activeView = viewUploads
								}
							})
							bar := ui.Progress(frac).Label(m.tr("上传进度", "Upload Progress")).FillWidth()
							if m.uploadTotal == 0 {
								bar.Indeterminate()
							}
						})
					} else if m.lastUploadErr != "" {
						ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Wrap(m.tr("上次上传错误: ", "Last upload error: ") + m.lastUploadErr).FontSize(t.Metrics.FontSizeS).Color(t.Danger).Grow(1)
							if len(m.uploadJobs) > 0 {
								if ui.Button(m.tr("查看上传队列页", "Open Upload Queue")).Variant(ui.ButtonDefault).Clicked() {
									m.activeView = viewUploads
								}
							}
						})
					} else if m.lastUploadURL != "" {
						ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Text(m.tr("工坊地址:", "Workshop URL:")).FontSize(t.Metrics.FontSizeS).Muted()
							if ui.Button(m.lastUploadURL).Variant(ui.ButtonLink).Clicked() {
								m.openWorkshopURL(m.lastUploadURL)
							}
							if len(m.uploadJobs) > 0 {
								if ui.Button(m.tr("查看上传队列页", "Open Upload Queue")).Variant(ui.ButtonDefault).Clicked() {
									m.activeView = viewUploads
								}
							}
						})
					}
				})
			})
		})
	})
}

func (m *Model) renderNewModModal(t ui.Theme) {
	ui.Modal(&m.showNewModal, m.tr("新建 Build 42 Mod", "New Build 42 Mod"), ui.ModalSpec{
		Description: m.tr("在 Workshop 目录下生成标准目录结构与 512x512 默认预览图。", "Scaffolds a standard Build 42 mod folder and 512x512 default preview image."),
		Width:       480,
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.TextField(&m.newFolder, m.tr("文件夹名", "Folder Name"), m.tr("例如 MyCoolMod", "e.g. MyCoolMod")).FillWidth()
			ui.TextField(&m.newModID, m.tr("Mod ID（留空同文件夹名）", "Mod ID (blank = folder name)"), m.tr("例如 MyCoolMod", "e.g. MyCoolMod")).FillWidth()
			ui.TextField(&m.newTitle, m.tr("显示标题", "Display Title"), m.tr("例如 My Cool Mod", "e.g. My Cool Mod")).FillWidth()
			ui.Row().FillWidth().Gap(8).Children(func() {
				ui.TextField(&m.newAuthor, m.tr("作者", "Author"), m.tr("可选", "Optional")).Grow(1)
				ui.TextField(&m.newVersion, m.tr("最低版本", "Min Version"), "42.0.0").Width(120)
			})
			ui.TextArea(&m.newDesc, m.tr("简介", "Description"), m.tr("Mod 功能简介...", "Mod description...")).FillWidth().Height(88)
		})
	}, func() {
		if ui.Button(m.tr("取消", "Cancel")).Variant(ui.ButtonDefault).Clicked() {
			m.showNewModal = false
		}
		if ui.Button(m.tr("创建", "Create")).Variant(ui.ButtonPrimary).Clicked() {
			m.createNewMod()
		}
	})
}

func (m *Model) renderPreviewModal(t ui.Theme) {
	ui.Modal(&m.showPreviewModal, m.tr("导入预览图", "Import Preview Image"), ui.ModalSpec{
		Description: m.tr("输入本地 PNG/JPEG 图片绝对路径，将自动居中裁剪并缩放为 512x512 PNG。", "Enter a local PNG/JPEG path. It will be center-cropped and resized to 512x512 PNG."),
		Width:       480,
	}, func() {
		ui.TextField(&m.previewSrcPath, m.tr("图片路径", "Image Path"), m.tr(`例如 C:\path\to\cover.png`, `e.g. C:\path\to\cover.png`)).FillWidth()
	}, func() {
		if ui.Button(m.tr("取消", "Cancel")).Variant(ui.ButtonDefault).Clicked() {
			m.showPreviewModal = false
		}
		if ui.Button(m.tr("转换并应用", "Convert & Apply")).Variant(ui.ButtonPrimary).Clicked() {
			m.importPreview()
		}
	})
}

func (m *Model) renderFilterCard(t ui.Theme) {
	badgeVariant := ui.ButtonDefault
	if !m.filterEnabled {
		badgeVariant = ui.ButtonDefault
	} else if m.cachedFilterHasErr {
		badgeVariant = ui.ButtonDanger
	} else if m.cachedExcludedCount > 0 {
		badgeVariant = ui.ButtonInfo
	} else {
		badgeVariant = ui.ButtonSuccess
	}

	ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(m.tr("上传文件过滤 (.workshopignore)", "Upload File Filter (.workshopignore)")).FontSize(15).Weight(ui.WeightSemibold).Grow(1)
			if m.cachedFilterBadge != "" {
				ui.Badge(m.cachedFilterBadge).Variant(badgeVariant)
			}
			if ui.Button(m.tr("填入常用模板", "Insert Template")).Variant(ui.ButtonDefault).Clicked() {
				m.fillSampleWorkshopIgnore()
			}
			if ui.Button(m.tr("保存 .workshopignore", "Save .workshopignore")).Variant(ui.ButtonSecondary).Clicked() {
				m.saveWorkshopIgnore()
			}
		})

		prevEnabled := m.filterEnabled
		ui.Checkbox(&m.filterEnabled, m.tr("自动过滤开发残留文件（兼容 ZBetterWorkshopUpload 默认规则与 .workshopignore）", "Auto-filter dev clutter (ZBetterWorkshopUpload defaults & .workshopignore)"))
		if m.filterEnabled != prevEnabled {
			m.onFilterToggled()
		}

		ui.Column().FillWidth().Gap(4).Children(func() {
			ui.Text(m.tr("当前 Mod 排除规则 (.workshopignore，支持 * / ? / **、目录末尾 / 与 ! 反选；简介支持 @include(\"相对路径\"))", "Exclude rules (.workshopignore: supports * / ? / **, trailing /, and ! negations; descriptions support @include(\"rel/path\"))")).FontSize(t.Metrics.FontSizeS).Muted()
			prevText := m.editIgnoreText
			ui.TextArea(&m.editIgnoreText, m.tr("过滤规则", "Ignore Rules"), m.tr("例如: *.zip、docs/、!important.log（留空并保存可删除）", "e.g. *.zip, docs/, !important.log (save empty to delete)"), ui.ShowScrollbar()).FillWidth().Height(96)
			if m.editIgnoreText != prevText {
				m.ignoreDirty = true
				m.rebuildFilterCacheForSelected()
			}
		})

		if m.cachedFilterSummary != "" {
			ui.Wrap(m.cachedFilterSummary).FontSize(t.Metrics.FontSizeS).Muted()
		}
		if len(m.cachedExcludedLines) > 0 {
			ui.Column().FillWidth().Pad(12).Gap(4).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
				ui.Text(m.tr("本次上传将被跳过的路径：", "Paths skipped on upload:")).FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium).Muted()
				for _, line := range m.cachedExcludedLines {
					ui.Wrap("- " + line).FontSize(t.Metrics.FontSizeS).Muted()
				}
				if m.cachedExcludedMore != "" {
					ui.Wrap(m.cachedExcludedMore).FontSize(t.Metrics.FontSizeS).Muted()
				}
			})
		}
	})
}

func (m *Model) renderConfirmModal(t ui.Theme) {
	idDesc := strings.TrimSpace(m.editID)
	if idDesc == "" {
		idDesc = m.tr("未绑定（将自动创建新创意工坊物品）", "Unassigned (creates a new Workshop item)")
	}
	ui.Modal(&m.showConfirmModal, m.tr("确认上传到 Steam 创意工坊", "Confirm Upload to Steam Workshop"), ui.ModalSpec{
		Description: m.tr("上传期间无需启动游戏，但请确保本机 Steam 客户端正在运行并已登录。", "No need to launch Project Zomboid; keep your local Steam client running and logged in."),
		Width:       480,
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if m.cachedPreviewBitmap.Width > 0 {
				ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
					ui.Image(m.cachedPreviewBitmap).
						Width(72).
						Height(72).
						Shrink(0).
						Radius(t.Metrics.RadiusControl).
						Border(1, t.Border).
						Hit(ui.ID(), m.tr("待上传预览图", "Upload preview image"))
					ui.Column().Grow(1).Gap(4).Children(func() {
						if it := m.selectedItem(); it != nil {
							ui.Text(m.tr("目录: ", "Folder: ") + it.FolderName).FontSize(t.Metrics.FontSizeS).Muted()
						}
						ui.Text(m.tr("标题: ", "Title: ") + m.editTitle).FontSize(t.Metrics.FontSizeM).Weight(ui.WeightMedium)
						ui.Text("Workshop ID: " + idDesc).FontSize(t.Metrics.FontSizeS).Muted()
						ui.Text(m.tr("可见性: ", "Visibility: ") + m.visLabel(workshop.IntToVisibility(m.editVisibilityIdx))).FontSize(t.Metrics.FontSizeS).Muted()
					})
				})
			} else {
				if it := m.selectedItem(); it != nil {
					ui.Text(m.tr("目录: ", "Folder: ") + it.FolderName).FontSize(t.Metrics.FontSizeS).Muted()
				}
				ui.Text(m.tr("标题: ", "Title: ") + m.editTitle).FontSize(t.Metrics.FontSizeM).Weight(ui.WeightMedium)
				ui.Text("Workshop ID: " + idDesc).FontSize(t.Metrics.FontSizeS).Muted()
				ui.Text(m.tr("可见性: ", "Visibility: ") + m.visLabel(workshop.IntToVisibility(m.editVisibilityIdx))).FontSize(t.Metrics.FontSizeS).Muted()
			}
			note := m.editChangeNote
			if note == "" {
				note = m.tr("（无更新日志）", "(no change note)")
			}
			ui.Text(m.tr("更新日志: ", "Change note: ") + note).FontSize(t.Metrics.FontSizeS).Muted()
			if m.cachedFilterSummary != "" {
				ui.Wrap(m.tr("文件过滤: ", "File filter: ") + m.cachedFilterSummary).FontSize(t.Metrics.FontSizeS).Muted()
			}
			if m.cachedLangSummary != "" {
				ui.Wrap(m.tr("推送语言: ", "Languages: ") + m.cachedLangSummary).FontSize(t.Metrics.FontSizeS).Muted()
			}
			if m.uploading {
				ui.Wrap(m.tr(
					"当前已有任务正在上传，确认后将自动加入队列尾部按顺序执行。",
					"Another upload is currently running; this mod will be queued to run next.",
				)).FontSize(t.Metrics.FontSizeS).Color(t.InfoColor())
			}
		})
	}, func() {
		if ui.Button(m.tr("取消", "Cancel")).Variant(ui.ButtonDefault).Clicked() {
			m.showConfirmModal = false
		}
		confirmLabel := m.tr("确认上传", "Upload")
		if m.uploading {
			confirmLabel = m.tr("加入队列", "Add to Queue")
		}
		if ui.Button(confirmLabel).Variant(ui.ButtonPrimary).Clicked() {
			m.startUpload()
		}
	})
}
