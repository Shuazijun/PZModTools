package gui

import (
	"fmt"
	"strings"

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

	if ui.Shortcut(ui.Primary, "s") && m.selectedItem() != nil {
		m.saveCurrent()
	}

	ui.Column().Fill().Background(t.Background).Children(func() {
		m.renderTopBar(t)
		ui.Divider()
		ui.Row().Grow(1).FillWidth().Children(func() {
			m.renderSidebar(t)
			ui.Divider()
			m.renderDetail(t)
		})
	})

	m.renderNewModModal(t)
	m.renderPreviewModal(t)
	m.renderConfirmModal(t)
	ui.Toasts(&m.toaster)
}

func (m *Model) renderTopBar(t ui.Theme) {
	ui.Row().FillWidth().PadX(16).PadY(12).Gap(12).Items(ui.Center).Background(t.Card).Children(func() {
		ui.Column().Gap(4).Grow(1).Children(func() {
			ui.Text("PZModTools").FontSize(18).Weight(ui.WeightBold).Color(t.Foreground)
			ui.Text(m.workshopDir).FontSize(t.Metrics.FontSizeS).Muted()
		})
		if ui.Button("新建 Mod").Variant(ui.ButtonPrimary).Clicked() {
			m.showNewModal = true
		}
		if ui.Button("核对工坊版本").Variant(ui.ButtonDefault).Disabled(m.syncing).Clicked() {
			m.StartSyncCheck("", true)
		}
		if ui.Button("刷新").Variant(ui.ButtonDefault).Clicked() {
			m.refresh("")
		}
		ui.Switch(&m.darkMode, "深色模式")
	})
}

func (m *Model) renderSidebar(t ui.Theme) {
	ui.Column().Width(272).Shrink(0).FillHeight().Background(t.Card).Pad(12).Gap(8).Children(func() {
		ui.TextField(&m.searchQuery, "搜索 Mod", "输入名称或 ID...").FillWidth()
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
						ui.Text("无匹配 Mod").FontSize(t.Metrics.FontSizeS).Muted()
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
				sub = "未发布"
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
			ui.Text("在线与本地版本核对").FontSize(15).Weight(ui.WeightSemibold).Grow(1)
			if m.cachedSyncBadge != "" {
				ui.Badge(m.cachedSyncBadge).Variant(syncBadgeVariant(m.cachedSyncStatus))
			}
			if ui.Button("重新核对").Variant(ui.ButtonDefault).Disabled(m.syncing).Clicked() {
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
			ui.Wrap("元数据差异: " + m.cachedSyncMetaDiff).FontSize(t.Metrics.FontSizeS).Color(t.WarningColor())
		}
		if len(m.cachedSyncDiffs) > 0 {
			ui.Column().FillWidth().Pad(12).Gap(4).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
				for i, line := range m.cachedSyncDiffs {
					ui.KeyInt(i)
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
			ui.Text("尚未选择任何 Mod").FontSize(16).Weight(ui.WeightMedium)
			ui.Text("从左侧列表选择 Mod，或点击右上角“新建 Mod”创建 Build 42 工程。").FontSize(t.Metrics.FontSizeS).Muted()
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
						ui.Badge("校验通过").Variant(ui.ButtonSuccess)
					} else {
						count := 0
						if rep != nil {
							count = len(rep.Issues)
						}
						ui.Badge(fmt.Sprintf("%d 个问题", count)).Variant(ui.ButtonDanger)
					}
					if m.cachedSyncBadge != "" {
						ui.Badge(m.cachedSyncBadge).Variant(syncBadgeVariant(m.cachedSyncStatus))
					}
				})
				ui.Wrap(it.FolderPath).FontSize(t.Metrics.FontSizeS).Muted()
			})
			ui.Row().Gap(8).Items(ui.Center).Shrink(0).Children(func() {
				if ui.Button("保存 workshop.txt").Variant(ui.ButtonSecondary).Clicked() {
					m.saveCurrent()
				}
				btnLabel := "更新并上传到创意工坊"
				if strings.TrimSpace(m.editID) == "" {
					btnLabel = "新建并上传到创意工坊"
				}
				if ui.Button(btnLabel).Variant(ui.ButtonPrimary).Disabled(m.uploading).Clicked() {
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
					ui.Text("元数据配置 (workshop.txt + workshop_i18n.json)").FontSize(15).Weight(ui.WeightSemibold)

					// Multi-language toolbar
					ui.Column().FillWidth().Pad(12).Gap(8).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
						ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Text("主语言 (workshop.txt):").FontSize(t.Metrics.FontSizeS).Muted()
							prevDef := m.editDefaultLang
							ui.Combobox(&m.editDefaultLang, m.steamLangCodes, workshop.SteamLanguageLabel, "主语言")
							if m.editDefaultLang != prevDef {
								m.i18nDirty = true
								if m.editActiveLang == m.editDefaultLang {
									m.editActiveLang = ""
								}
								m.rebuildDerivedCache()
							}
							ui.Text("添加翻译:").FontSize(t.Metrics.FontSizeS).Muted()
							ui.Combobox(&m.editAddLang, m.steamLangCodes, workshop.SteamLanguageLabel, "添加语言")
							if ui.Button("添加语言").Variant(ui.ButtonDefault).Clicked() {
								m.addTranslationLang(m.editAddLang)
							}
							if m.editActiveLang != "" {
								if ui.Button("移除该语言").Variant(ui.ButtonDanger).Clicked() {
									m.removeActiveTranslation()
								}
							}
						})
						ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							defVariant := ui.ButtonDefault
							if m.editActiveLang == "" {
								defVariant = ui.ButtonPrimary
							}
							if ui.Button("默认 (" + m.editDefaultLang + ")").Variant(defVariant).Clicked() {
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
							if m.editActiveLang == "" {
								ui.Text("标题 (title)").FontSize(t.Metrics.FontSizeS).Muted()
								prev := m.editTitle
								ui.TextField(&m.editTitle, "标题", "Mod 显示标题").FillWidth()
								if m.editTitle != prev {
									m.dirty = true
								}
							} else {
								ui.Text("标题 (" + m.editActiveLang + "，留空回退默认)").FontSize(t.Metrics.FontSizeS).Muted()
								prev := m.editLangTitle
								ui.TextField(&m.editLangTitle, "多语言标题", "留空则沿用主语言标题").FillWidth()
								if m.editLangTitle != prev {
									m.i18nDirty = true
									m.flushActiveTranslation()
								}
							}
						})
						ui.Column().Width(220).Gap(4).Children(func() {
							ui.Text("Workshop ID（留空则新建）").FontSize(t.Metrics.FontSizeS).Muted()
							prev := m.editID
							ui.TextField(&m.editID, "Workshop ID", "纯数字或留空").FillWidth()
							if m.editID != prev {
								m.dirty = true
								m.rebuildDerivedCache()
							}
						})
					})

					ui.Column().FillWidth().Gap(4).Children(func() {
						ui.Text("可见性 (visibility)").FontSize(t.Metrics.FontSizeS).Muted()
						prevVis := m.editVisibilityIdx
						indices := []int{0, 1, 2, 3}
						ui.Choice(&m.editVisibilityIdx, indices, func(i int) string {
							return visLabel(workshop.IntToVisibility(i))
						})
						if m.editVisibilityIdx != prevVis {
							m.dirty = true
						}
					})

					// Preview image row
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						previewText := "preview.png 未就绪"
						if rep != nil && rep.PreviewWidth > 0 {
							previewText = fmt.Sprintf("preview.png: %dx%d (%d KB)", rep.PreviewWidth, rep.PreviewHeight, (rep.PreviewBytes+1023)/1024)
						}
						ui.Text(previewText).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
						if ui.Button("生成默认预览图").Variant(ui.ButtonDefault).Clicked() {
							m.generateDefaultPreview()
						}
						if ui.Button("导入预览图").Variant(ui.ButtonDefault).Clicked() {
							m.showPreviewModal = true
						}
					})

					ui.Column().FillWidth().Gap(4).Children(func() {
						if m.editActiveLang == "" {
							ui.Text("简介 (description)").FontSize(t.Metrics.FontSizeS).Muted()
							prevDesc := m.editDesc
							ui.TextArea(&m.editDesc, "简介", "支持多行简介与 Steam BBCode...", ui.ShowScrollbar()).FillWidth().Height(120)
							if m.editDesc != prevDesc {
								m.dirty = true
								m.rebuildDerivedCache()
							}
						} else {
							ui.Text("简介 (" + m.editActiveLang + "，留空回退默认)").FontSize(t.Metrics.FontSizeS).Muted()
							prevDesc := m.editLangDesc
							ui.TextArea(&m.editLangDesc, "多语言简介", "留空则沿用主语言简介...", ui.ShowScrollbar()).FillWidth().Height(120)
							if m.editLangDesc != prevDesc {
								m.i18nDirty = true
								m.flushActiveTranslation()
								m.rebuildDerivedCache()
							}
						}
					})

					ui.Column().FillWidth().Pad(12).Gap(8).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
						ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
							ui.Text("提交描述预览（Steam BBCode 渲染 + 自动附加 ID）").FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium).Muted().Grow(1)
							ui.Checkbox(&m.previewShowRaw, "查看源码")
						})
						if m.previewShowRaw {
							ui.Wrap(m.cachedPreviewDesc).FontSize(t.Metrics.FontSizeS).Color(t.Foreground)
						} else {
							uimarkdown.View("提交描述预览", &m.previewMD).FillWidth()
						}
					})
				})

				// Tags card
				ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Text("标签 (tags)").FontSize(15).Weight(ui.WeightSemibold)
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
						ui.Text("内容校验结果").FontSize(15).Weight(ui.WeightSemibold).Grow(1)
						if ui.Button("重新校验").Variant(ui.ButtonDefault).Clicked() {
							m.revalidateCurrent()
						}
					})
					if len(m.cachedIssueLines) == 0 {
						ui.Text("所有原版 SteamWorkshopItem 校验规则均已通过。").FontSize(t.Metrics.FontSizeS).Color(t.Success)
					} else {
						for i, line := range m.cachedIssueLines {
							ui.KeyInt(i)
							ui.Wrap(line).FontSize(t.Metrics.FontSizeS).Color(t.Danger)
						}
					}
				})

				m.renderFilterCard(t)

				// Publish card
				ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
					ui.Text("发布状态与更新日志").FontSize(15).Weight(ui.WeightSemibold)
					ui.TextField(&m.editChangeNote, "更新日志 (Change Note)", "本次更新内容说明（可选）").FillWidth()

					if m.uploading {
						frac := float32(0)
						if m.uploadTotal > 0 {
							frac = float32(m.uploadProcessed) / float32(m.uploadTotal)
						}
						ui.Column().FillWidth().Gap(4).Children(func() {
							ui.Text(m.uploadStatus).FontSize(t.Metrics.FontSizeS).Muted()
							bar := ui.Progress(frac).Label("上传进度").FillWidth()
							if m.uploadTotal == 0 {
								bar.Indeterminate()
							}
						})
					} else if m.lastUploadErr != "" {
						ui.Wrap("上次上传错误: " + m.lastUploadErr).FontSize(t.Metrics.FontSizeS).Color(t.Danger)
					} else if m.lastUploadURL != "" {
						ui.Text("工坊地址: " + m.lastUploadURL).FontSize(t.Metrics.FontSizeS).Muted()
					}
				})
			})
		})
	})
}

func (m *Model) renderNewModModal(t ui.Theme) {
	ui.Modal(&m.showNewModal, "新建 Build 42 Mod", ui.ModalSpec{
		Description: "在 Workshop 目录下生成标准目录结构与 512x512 默认预览图。",
		Width:       480,
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.TextField(&m.newFolder, "文件夹名", "例如 MyCoolMod").FillWidth()
			ui.TextField(&m.newModID, "Mod ID（留空同文件夹名）", "例如 MyCoolMod").FillWidth()
			ui.TextField(&m.newTitle, "显示标题", "例如 My Cool Mod").FillWidth()
			ui.Row().FillWidth().Gap(8).Children(func() {
				ui.TextField(&m.newAuthor, "作者", "可选").Grow(1)
				ui.TextField(&m.newVersion, "最低版本", "42.0.0").Width(120)
			})
			ui.TextArea(&m.newDesc, "简介", "Mod 功能简介...").FillWidth().Height(88)
		})
	}, func() {
		if ui.Button("取消").Variant(ui.ButtonDefault).Clicked() {
			m.showNewModal = false
		}
		if ui.Button("创建").Variant(ui.ButtonPrimary).Clicked() {
			m.createNewMod()
		}
	})
}

func (m *Model) renderPreviewModal(t ui.Theme) {
	ui.Modal(&m.showPreviewModal, "导入预览图", ui.ModalSpec{
		Description: "输入本地 PNG/JPEG 图片绝对路径，将自动居中裁剪并缩放为 512x512 PNG。",
		Width:       480,
	}, func() {
		ui.TextField(&m.previewSrcPath, "图片路径", `例如 C:\path\to\cover.png`).FillWidth()
	}, func() {
		if ui.Button("取消").Variant(ui.ButtonDefault).Clicked() {
			m.showPreviewModal = false
		}
		if ui.Button("转换并应用").Variant(ui.ButtonPrimary).Clicked() {
			m.importPreview()
		}
	})
}

func (m *Model) renderFilterCard(t ui.Theme) {
	badgeVariant := ui.ButtonDefault
	if !m.filterEnabled {
		badgeVariant = ui.ButtonDefault
	} else if m.cachedExcludedCount > 0 {
		badgeVariant = ui.ButtonInfo
	} else if m.cachedFilterBadge == "规则错误" {
		badgeVariant = ui.ButtonDanger
	} else {
		badgeVariant = ui.ButtonSuccess
	}

	ui.Column().FillWidth().Pad(16).Gap(12).Background(t.Card).Border(1, t.Border).Radius(t.Metrics.RadiusSurface).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("上传文件过滤 (.workshopignore)").FontSize(15).Weight(ui.WeightSemibold).Grow(1)
			if m.cachedFilterBadge != "" {
				ui.Badge(m.cachedFilterBadge).Variant(badgeVariant)
			}
			if ui.Button("填入常用模板").Variant(ui.ButtonDefault).Clicked() {
				m.fillSampleWorkshopIgnore()
			}
			if ui.Button("保存 .workshopignore").Variant(ui.ButtonSecondary).Clicked() {
				m.saveWorkshopIgnore()
			}
		})

		prevEnabled := m.filterEnabled
		ui.Checkbox(&m.filterEnabled, "自动过滤开发残留文件（兼容 ZBetterWorkshopUpload 默认规则与 .workshopignore）")
		if m.filterEnabled != prevEnabled {
			m.onFilterToggled()
		}

		ui.Column().FillWidth().Gap(4).Children(func() {
			ui.Text("当前 Mod 排除规则 (.workshopignore，支持 * / ? / **、目录末尾 / 与 ! 反选；简介支持 @include(\"相对路径\"))").FontSize(t.Metrics.FontSizeS).Muted()
			prevText := m.editIgnoreText
			ui.TextArea(&m.editIgnoreText, "过滤规则", "例如: *.zip、docs/、!important.log（留空并保存可删除）", ui.ShowScrollbar()).FillWidth().Height(96)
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
				ui.Text("本次上传将被跳过的路径：").FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium).Muted()
				for i, line := range m.cachedExcludedLines {
					ui.KeyInt(i)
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
		idDesc = "未绑定（将自动创建新创意工坊物品）"
	}
	ui.Modal(&m.showConfirmModal, "确认上传到 Steam 创意工坊", ui.ModalSpec{
		Description: "上传期间无需启动游戏，但请确保本机 Steam 客户端正在运行并已登录。",
		Width:       480,
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Text("标题: " + m.editTitle).FontSize(t.Metrics.FontSizeM).Weight(ui.WeightMedium)
			ui.Text("Workshop ID: " + idDesc).FontSize(t.Metrics.FontSizeS).Muted()
			ui.Text("可见性: " + visLabel(workshop.IntToVisibility(m.editVisibilityIdx))).FontSize(t.Metrics.FontSizeS).Muted()
			note := m.editChangeNote
			if note == "" {
				note = "（无更新日志）"
			}
			ui.Text("更新日志: " + note).FontSize(t.Metrics.FontSizeS).Muted()
			if m.cachedFilterSummary != "" {
				ui.Wrap("文件过滤: " + m.cachedFilterSummary).FontSize(t.Metrics.FontSizeS).Muted()
			}
			if m.cachedLangSummary != "" {
				ui.Wrap("推送语言: " + m.cachedLangSummary).FontSize(t.Metrics.FontSizeS).Muted()
			}
		})
	}, func() {
		if ui.Button("取消").Variant(ui.ButtonDefault).Clicked() {
			m.showConfirmModal = false
		}
		if ui.Button("确认上传").Variant(ui.ButtonPrimary).Clicked() {
			m.startUpload()
		}
	})
}
