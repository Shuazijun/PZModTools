package gui

import (
	"fmt"
	"strings"

	"pzmodtools/internal/workshop"

	"github.com/vivaui/viva/ui"
)

func (m *Model) renderUploadPage(t ui.Theme) {
	ui.Row().Grow(1).FillWidth().Children(func() {
		m.renderBatchSelectPane(t)
		ui.Divider()
		m.renderUploadQueuePane(t)
	})
}

func (m *Model) renderBatchSelectPane(t ui.Theme) {
	ui.Column().Width(390).Shrink(0).FillHeight().Background(t.Card).Pad(16).Gap(10).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(m.tr("批量选择 Mod", "Batch Select Mods")).FontSize(15).Weight(ui.WeightSemibold).Grow(1)
			ui.Badge(m.cachedQueue.selectedBadge).Variant(ui.ButtonDefault)
		})

		ui.Flow().FillWidth().Gap(6).Children(func() {
			if ui.Button(m.tr("勾选待推送", "Out of Sync")).Variant(ui.ButtonDefault).Clicked() {
				m.selectBatchOutOfSync()
			}
			if ui.Button(m.tr("勾选全部有效", "All Valid")).Variant(ui.ButtonDefault).Clicked() {
				m.selectBatchValid()
			}
			if ui.Button(m.tr("清空勾选", "Clear")).Variant(ui.ButtonDefault).Disabled(m.cachedQueue.selectedCount == 0).Clicked() {
				m.clearBatchSelection()
			}
		})

		ui.TextField(&m.batchSearchQuery, m.tr("筛选批量列表", "Filter Batch List"), m.tr("输入名称或 ID...", "Filter by name or ID...")).FillWidth()
		ui.TextField(&m.batchChangeNote, m.tr("批量更新日志", "Batch Change Note"), m.tr("统一附加到本次批量任务（可选）", "Optional change note for all selected mods")).FillWidth()
		ui.Divider()

		query := strings.ToLower(strings.TrimSpace(m.batchSearchQuery))
		ui.Scroll().Grow(1).FillWidth().Scrollbars().Children(func() {
			ui.Column().FillWidth().Gap(6).Children(func() {
				shown := 0
				for i, it := range m.items {
					if query != "" &&
						!strings.Contains(strings.ToLower(it.FolderName), query) &&
						!strings.Contains(strings.ToLower(it.Title), query) &&
						!strings.Contains(strings.ToLower(it.ID), query) {
						continue
					}
					shown++
					m.renderBatchSelectItem(t, i, it)
				}
				if shown == 0 {
					ui.Column().FillWidth().Pad(16).Items(ui.Center).Children(func() {
						ui.Text(m.tr("无匹配 Mod", "No matching mods")).FontSize(t.Metrics.FontSizeS).Muted()
					})
				}
			})
		})

		ui.Divider()
		btnLabel := m.tr("批量上传选中项", "Batch Upload Selected")
		if ui.Button(btnLabel).Variant(ui.ButtonPrimary).FillWidth().Disabled(m.cachedQueue.selectedCount == 0).Clicked() {
			m.openBatchConfirmModal()
		}
	})
}

func (m *Model) renderBatchSelectItem(t ui.Theme, idx int, it *workshop.Item) {
	ui.KeyInt(idx)
	checked := m.batchSelected[it.FolderPath]
	rep := m.reports[it.FolderPath]
	valid := rep != nil && rep.Valid()
	dupOwner := m.findDuplicateIDOwner(it.FolderPath, it.ID)

	bg := t.Card
	borderColor := t.Border
	if checked {
		bg = t.Accent
		borderColor = t.Primary
	}

	ui.Column().FillWidth().Pad(8).Gap(4).Radius(t.Metrics.RadiusControl).Background(bg).Border(1, borderColor).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			prev := checked
			ui.Row().Grow(1).Items(ui.Center).Children(func() {
				ui.Checkbox(&checked, it.FolderName)
			})
			if checked != prev {
				m.toggleBatchSelect(it.FolderPath, checked)
			}
			if dupOwner != "" {
				ui.Badge(m.tr("重复 ID", "Dup ID")).Variant(ui.ButtonDanger)
			}
			if valid {
				ui.Badge("OK").Variant(ui.ButtonSuccess)
			} else {
				ui.Badge("ERR").Variant(ui.ButtonDanger)
			}
		})

		info, ok := m.cachedSidebarSync[it.FolderPath]
		sub := it.ID
		if sub == "" {
			sub = m.tr("未发布", "Unpublished")
		}
		subColor := t.MutedForeground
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
}

func (m *Model) renderUploadQueuePane(t ui.Theme) {
	c := m.cachedQueue
	ui.Column().Grow(1).FillHeight().Children(func() {
		ui.Column().FillWidth().PadX(20).PadY(14).Gap(10).Background(t.Card).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(m.tr("上传进度队列", "Upload Queue & Progress")).FontSize(16).Weight(ui.WeightSemibold).Grow(1)
				if c.total > 0 {
					if c.succeeded > 0 {
						ui.Badge(m.tr(fmt.Sprintf("成功 %d", c.succeeded), fmt.Sprintf("OK %d", c.succeeded))).Variant(ui.ButtonSuccess)
					}
					if c.failed > 0 {
						ui.Badge(m.tr(fmt.Sprintf("失败 %d", c.failed), fmt.Sprintf("Fail %d", c.failed))).Variant(ui.ButtonDanger)
					}
					if c.cancelled > 0 {
						ui.Badge(m.tr(fmt.Sprintf("取消 %d", c.cancelled), fmt.Sprintf("Cancel %d", c.cancelled))).Variant(ui.ButtonWarning)
					}
					if c.uploading > 0 {
						ui.Badge(m.tr(fmt.Sprintf("进行中 %d", c.uploading), fmt.Sprintf("Active %d", c.uploading))).Variant(ui.ButtonInfo)
					}
					if c.queued > 0 {
						ui.Badge(m.tr(fmt.Sprintf("排队 %d", c.queued), fmt.Sprintf("Queued %d", c.queued))).Variant(ui.ButtonDefault)
					}
				}
			})

			ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if ui.Button(m.tr("停止队列", "Stop Queue")).Variant(ui.ButtonDanger).Disabled(!m.uploading).Clicked() {
					m.stopUploadQueue()
				}
				if ui.Button(m.tr("重试失败", "Retry Failed")).Variant(ui.ButtonDefault).Disabled(c.failed+c.cancelled == 0).Clicked() {
					m.retryFailedUploads()
				}
				if ui.Button(m.tr("清空已完成", "Clear Finished")).Variant(ui.ButtonDefault).Disabled(c.doneCount == 0).Clicked() {
					m.clearFinishedUploads()
				}
			})

			if c.total > 0 {
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Text(c.summaryText).FontSize(t.Metrics.FontSizeS).Muted()
					ui.Progress(c.overallFrac).Label(m.tr("批量总上传进度", "Overall Batch Progress")).FillWidth()
				})
			}
		})
		ui.Divider()

		ui.Scroll().Grow(1).FillWidth().Scrollbars().Children(func() {
			if len(m.uploadJobs) == 0 {
				ui.Column().FillWidth().Pad(32).Gap(8).Items(ui.Center).Children(func() {
					ui.Text(m.tr("当前上传队列为空", "Upload Queue Is Empty")).FontSize(15).Weight(ui.WeightMedium)
					ui.Column().FillWidth().Children(func() {
						ui.Wrap(m.tr(
							"在左侧勾选多个 Mod 后点击“批量上传选中项”，或从编辑器发起单 Mod 上传，所有任务将按顺序独立执行并在此实时展示进度。",
							"Select mods on the left and click \"Batch Upload Selected\", or start a single upload from the editor. All jobs execute sequentially and report live progress here.",
						)).FillWidth().FontSize(t.Metrics.FontSizeS).Muted()
					})
				})
				return
			}
			ui.Column().FillWidth().Pad(20).Gap(12).Children(func() {
				for _, job := range m.uploadJobs {
					m.renderUploadJobCard(t, job)
				}
			})
		})
	})
}

func (m *Model) renderUploadJobCard(t ui.Theme, job *uploadJob) {
	ui.KeyInt(job.id)
	borderColor := t.Border
	switch job.status {
	case jobUploading:
		borderColor = t.Primary
	case jobFailed:
		borderColor = t.Danger
	}

	ui.Column().FillWidth().Pad(16).Gap(8).Background(t.Card).Border(1, borderColor).Radius(t.Metrics.RadiusSurface).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(fmt.Sprintf("#%d · %s", job.id, job.folderName)).FontSize(15).Weight(ui.WeightSemibold).Color(t.Foreground).Grow(1)
			if job.cachedDuration != "" {
				ui.Text(job.cachedDuration).FontSize(t.Metrics.FontSizeS).Muted()
			}
			ui.Badge(job.cachedBadge).Variant(job.cachedBadgeVariant)
		})

		if job.cachedMeta != "" {
			ui.Wrap(job.cachedMeta).FontSize(t.Metrics.FontSizeS).Muted()
		}

		if job.status == jobUploading || job.status == jobQueued {
			frac := float32(0)
			if job.total > 0 {
				frac = float32(job.processed) / float32(job.total)
				if frac > 1 {
					frac = 1
				}
			}
			ui.Column().FillWidth().Gap(4).Children(func() {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(job.statusText).FontSize(t.Metrics.FontSizeS).Color(t.Foreground).Grow(1)
					if job.cachedProgressText != "" {
						ui.Text(job.cachedProgressText).FontSize(t.Metrics.FontSizeS).Muted()
					}
				})
				bar := ui.Progress(frac).Label(job.folderName + " " + m.tr("上传进度", "upload progress")).FillWidth()
				if job.status == jobUploading && job.total == 0 {
					bar.Indeterminate()
				}
			})
		} else if job.status == jobSucceeded {
			ui.Column().FillWidth().Gap(4).Children(func() {
				ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(m.tr("工坊地址:", "Workshop URL:")).FontSize(t.Metrics.FontSizeS).Color(t.Success)
					if ui.Button(job.resultURL).Variant(ui.ButtonLink).Clicked() {
						m.openWorkshopURL(job.resultURL)
					}
					if ui.Button(m.tr("在编辑器中查看", "Open in Editor")).Variant(ui.ButtonDefault).Clicked() {
						m.openJobInEditor(job.folderPath)
					}
				})
				if job.needsEULA {
					ui.Wrap(m.tr("提示：请在 Steam 客户端中接受创意工坊法律协议。", "Note: Please accept the Steam Workshop Subscriber Agreement in Steam.")).FontSize(t.Metrics.FontSizeS).Color(t.WarningColor())
				}
			})
		} else if job.status == jobFailed {
			ui.Column().FillWidth().Gap(6).Children(func() {
				ui.Wrap(job.errMsg).FontSize(t.Metrics.FontSizeS).Color(t.Danger)
				ui.Flow().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					if ui.Button(m.tr("重试", "Retry")).Variant(ui.ButtonSecondary).Clicked() {
						m.retrySingleJob(job.id)
					}
					if ui.Button(m.tr("在编辑器中查看", "Open in Editor")).Variant(ui.ButtonDefault).Clicked() {
						m.openJobInEditor(job.folderPath)
					}
					if workshop.IsValidSteamID(strings.TrimSpace(job.workshopID)) {
						if ui.Button(m.tr("打开工坊页", "Open Workshop Page")).Variant(ui.ButtonLink).Clicked() {
							m.openWorkshopURL("https://steamcommunity.com/sharedfiles/filedetails/?id=" + strings.TrimSpace(job.workshopID))
						}
					}
				})
			})
		} else if job.status == jobCancelled {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(m.tr("任务已取消，未继续上传。", "Cancelled before completion.")).FontSize(t.Metrics.FontSizeS).Muted().Grow(1)
				if ui.Button(m.tr("重试", "Retry")).Variant(ui.ButtonSecondary).Clicked() {
					m.retrySingleJob(job.id)
				}
			})
		}
	})
}

func (m *Model) renderBatchConfirmModal(t ui.Theme) {
	note := m.batchChangeNote
	if strings.TrimSpace(note) == "" {
		note = m.tr("（无更新日志）", "(no change note)")
	}
	ui.Modal(&m.showBatchConfirmModal, m.tr("确认批量上传到 Steam 创意工坊", "Confirm Batch Upload to Steam Workshop"), ui.ModalSpec{
		Description: m.tr(
			"所有任务将复用同一个 Steamworks 连接按顺序逐个上传，每个任务严格绑定各自的目录与 Workshop ID。",
			"All jobs share one Steamworks session and execute sequentially, strictly bound to each mod folder and Workshop ID.",
		),
		Width: 540,
	}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Text(m.tr(
				fmt.Sprintf("即将上传 %d 个 Mod", len(m.batchPreflightItems)),
				fmt.Sprintf("About to upload %d mod(s)", len(m.batchPreflightItems)),
			)).FontSize(t.Metrics.FontSizeM).Weight(ui.WeightMedium)
			ui.Wrap(m.tr("更新日志: ", "Change note: ") + note).FontSize(t.Metrics.FontSizeS).Muted()
			ui.Divider()
			ui.Scroll().FillWidth().Height(220).Scrollbars().Children(func() {
				ui.Column().FillWidth().Gap(4).Children(func() {
					for i, it := range m.batchPreflightItems {
						ui.KeyInt(i)
						idText := strings.TrimSpace(it.ID)
						if idText == "" {
							idText = m.tr("新建物品", "New item")
						}
						ui.Row().FillWidth().Pad(6).Gap(8).Items(ui.Center).Background(t.Muted).Radius(t.Metrics.RadiusControl).Children(func() {
							ui.Text(it.FolderName).FontSize(t.Metrics.FontSizeS).Weight(ui.WeightMedium).Grow(1)
							ui.Text("ID: " + idText).FontSize(t.Metrics.FontSizeS).Muted()
						})
					}
				})
			})
		})
	}, func() {
		if ui.Button(m.tr("取消", "Cancel")).Variant(ui.ButtonDefault).Clicked() {
			m.showBatchConfirmModal = false
		}
		if ui.Button(m.tr("确认批量上传", "Start Batch Upload")).Variant(ui.ButtonPrimary).Clicked() {
			m.startBatchUpload()
		}
	})
}
