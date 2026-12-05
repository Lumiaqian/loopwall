# GlassSegmented

Liquid Glass 分段控件：一条胶囊轨道，一块玻璃透镜压在选中段上，可点、可拖、可用键盘切换。

源码为 `glass_controls.go` 的 `glassSegmented(c, &selected, label, labels...)`，选中项改变时返回 `true`。

**交互**
- 点击某段，滑钮从当前位置滑向选中段。水平移动超过 3px 后滑钮跟手，松手从当前位置吸附到最近的一段。
- 玻璃滑钮移动时变清透，透镜下的文字最多放大到 1.08 倍。无玻璃档用 `solid-raised` 和 `shadow-raised` 绘制同尺寸滑钮。
- 左右方向键选择相邻段，Home / End 选择两端，Enter / Space 选择当前聚焦的段。
- 减弱动态效果时，点击或松手即就位，滑钮保持静止样式。

**调用方提供**
- `*int` 选中索引、一个用于无障碍的标签（「外观」「切换时机」）和 2–3 个短标签（2–4 个汉字）。
- 返回 true 时保存设置。

**规格**使用 `segment-track-height`（与搜索栏相同），轨道内边距 3px，按最宽标签等分。玻璃档轨道为 `surface` 底和 `hairline`，滑钮以 `lens-rim` 显示膨胀时的边缘高光。标签为 12px，选中项用 `text` 半粗体。玻璃档未选中项用 `text-on-backdrop-muted` 和 `text-halo`，无玻璃档用 `text-muted`，高对比度下各段均用 `text`。

**不要**：超过 3 段，或标签长短悬殊；那种情况改用菜单按钮。
