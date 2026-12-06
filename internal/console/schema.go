package console

import (
	"astralhub.local/astralhub/internal/config"
)

type OptionDef struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

type VisibleRule struct {
	Field  string `json:"field"`
	Equals any    `json:"equals"`
}

type FieldDef struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	Description string       `json:"description,omitempty"`
	Type        string       `json:"type"` // "boolean", "select", "integer", "number", "string"
	Default     any          `json:"default"`
	Min         *float64     `json:"min,omitempty"`
	Max         *float64     `json:"max,omitempty"`
	Step        *float64     `json:"step,omitempty"`
	Options     []OptionDef  `json:"options,omitempty"`
	VisibleWhen *VisibleRule `json:"visibleWhen,omitempty"`
}

type TaskSchema struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"` // daily, nightmare, farm, merge, enhance, change, trigger
	Title      string     `json:"title"`
	Subtitle   string     `json:"subtitle"`
	DefaultOn  bool       `json:"defaultOn"`
	Continuous bool       `json:"continuous,omitempty"` // runs until manually stopped
	Fields     []FieldDef `json:"fields"`
}

type GameSchema struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Badge string       `json:"badge"`
	Tasks []TaskSchema `json:"tasks"`
}

type TaskState struct {
	ID         string         `json:"id"`
	Source     string         `json:"source,omitempty"`     // "plugin" (default) or "workflow"
	Mode       string         `json:"mode,omitempty"`       // "queue" (default) or "daemon" (resident background task)
	PluginTask string         `json:"pluginTask,omitempty"` // plugin task schema ID (defaults to ID when source=="plugin")
	WorkflowID string         `json:"workflowId,omitempty"` // Yotta workflow ID when source=="workflow"
	Title      string         `json:"title,omitempty"`      // Display title override (required for workflow tasks)
	Subtitle   string         `json:"subtitle,omitempty"`   // Subtitle override
	Enabled    bool           `json:"enabled"`
	Params     map[string]any `json:"params,omitempty"`
}

func (t TaskState) IsDaemon() bool {
	return t.Mode == "daemon"
}

type GameSpace struct {
	ID                string      `json:"id"`
	Name              string      `json:"name"`
	IconText          string      `json:"iconText,omitempty"`          // 1-2 chars or emoji
	IconImage         string      `json:"iconImage,omitempty"`         // optional data:image/... URL
	Subtitle          string      `json:"subtitle,omitempty"`
	DefaultTargetSlot string      `json:"defaultTargetSlot,omitempty"` // default Yotta target slot auto-bound to workflows in this game
	Tasks             []TaskState `json:"tasks"`
}

type GlobalSettings struct {
	config.GlobalConfig
	TeamOverride string `json:"teamOverride"`
}

type PersistedState struct {
	ActiveGame string         `json:"activeGame"`
	Games      []GameSpace    `json:"games"`
	Tasks      []TaskState    `json:"tasks,omitempty"` // mirrored active game's tasks for backward compatibility
	Global     GlobalSettings `json:"global"`
}

func fptr(v float64) *float64 { return &v }

func DefaultSchemas() []GameSchema {
	return []GameSchema{
		{
			ID:    "wuwa",
			Name:  "鸣潮",
			Badge: "v3.8.19",
			Tasks: []TaskSchema{
				{
					ID:        "daily",
					Kind:      "daily",
					Title:     "每日一条龙",
					Subtitle:  "清体力 + 寻路领奖 + 每日活跃 / 邮件 / 电台",
					DefaultOn: true,
					Fields: []FieldDef{
						{
							Key: "farm_mode", Label: "体力刷取类型", Type: "select", Default: "cultivation",
							Options: []OptionDef{
								{Value: "cultivation", Label: "养成目标引导清体（无目标自动回落无音区）"},
								{Value: "tacet", Label: "无音区（Tacet Suppression）"},
								{Value: "forgery", Label: "凝素领域（Forgery Challenge）"},
								{Value: "simulation", Label: "模拟领域（Simulation Challenge）"},
								{Value: "none", Label: "跳过刷体力（仅领每日/邮件/电台）"},
							},
						},
						{Key: "tacet_index", Label: "无音区序号（从上往下第几个）", Type: "integer", Default: 1, Min: fptr(1), Max: fptr(15), VisibleWhen: &VisibleRule{Field: "farm_mode", Equals: "tacet"}},
						{Key: "forgery_index", Label: "凝素领域序号（从上往下第几个）", Type: "integer", Default: 1, Min: fptr(1), Max: fptr(15), VisibleWhen: &VisibleRule{Field: "farm_mode", Equals: "forgery"}},
						{
							Key: "sim_material", Label: "模拟领域材料", Type: "select", Default: "Resonator EXP",
							VisibleWhen: &VisibleRule{Field: "farm_mode", Equals: "simulation"},
							Options: []OptionDef{
								{Value: "Resonator EXP", Label: "共鸣者经验"},
								{Value: "Weapon EXP", Label: "武器经验"},
								{Value: "Shell Credit", Label: "贝币"},
							},
						},
						{Key: "farm_all_stamina", Label: "清空全部体力（关闭则仅清日常所需）", Type: "boolean", Default: true},
						{Key: "do_claim_daily", Label: "领取每日活跃奖励", Type: "boolean", Default: true},
						{Key: "do_claim_mail", Label: "一键领取邮箱", Type: "boolean", Default: true},
						{Key: "do_claim_bp", Label: "领取先约电台奖励", Type: "boolean", Default: true},
					},
				},
				{
					ID:        "nightmare",
					Kind:      "nightmare",
					Title:     "梦魇巢穴扫荡",
					Subtitle:  "残象聚落与梦魇祓除自动传送清理与吸收",
					DefaultOn: true,
					Fields: []FieldDef{
						{
							Key: "mode", Label: "扫荡模式", Type: "select", Default: "daily",
							Options: []OptionDef{
								{Value: "daily", Label: "每日单刷（完成日常即停）"},
								{Value: "all", Label: "全部扫荡（残象聚落 + 梦魇祓除）"},
							},
						},
					},
				},
				{
					ID:        "farm",
					Kind:      "farm",
					Title:     "4C Boss 声骸刷取",
					Subtitle:  "支持全部 10 种特殊 Boss 机制、开场无敌等待与死亡重进",
					DefaultOn: false,
					Fields: []FieldDef{
						{
							Key: "category", Label: "Boss 来源分类", Type: "select", Default: "boss",
							Options: []OptionDef{
								{Value: "boss", Label: "强敌讨伐（索拉指南 · 常规 4C）"},
								{Value: "nightmare", Label: "梦魇强敌（索拉指南 · 梦魇 4C）"},
								{Value: "weekly", Label: "战歌重奏（周本 Boss）"},
								{Value: "manual", Label: "原地手动站位刷（不传送）"},
							},
						},
						{Key: "ordinal", Label: "索拉指南列表第几个 Boss（从 1 开始）", Type: "integer", Default: 1, Min: fptr(1), Max: fptr(30)},
						{
							Key: "profile", Label: "特殊 Boss 机制适配", Description: "若刷下列特定 Boss 请对应选择，其余选通用即可", Type: "select", Default: "Other",
							Options: []OptionDef{
								{Value: "Other", Label: "通用 Boss（默认）"},
								{Value: "Nightmare: Hecate", Label: "梦魇·赫卡忒（Nightmare: Hecate）"},
								{Value: "Lorelei", Label: "罗蕾莱（Lorelei · 自动切夜晚）"},
								{Value: "Sentry Construct", Label: "异构武装（Sentry Construct）"},
								{Value: "Fallacy of No Return", Label: "无归的谬误（Fallacy of No Return）"},
								{Value: "Lioness of Glory", Label: "荣耀狮像（Lioness of Glory）"},
								{Value: "Lady of the Sea", Label: "海之女（Lady of the Sea）"},
								{Value: "Fenrico", Label: "芬莱克（Fenrico）"},
								{Value: "Nameless Explorer", Label: "无名探索者（Nameless Explorer）"},
								{Value: "Hyvatia", Label: "希瓦蒂亚（Hyvatia）"},
							},
						},
						{Key: "rounds", Label: "刷取次数（轮）", Type: "integer", Default: 20, Min: fptr(1), Max: fptr(10000)},
						{Key: "combat_wait", Label: "战斗前等待秒数（应对开场动画无敌帧）", Description: "部分 Boss 开局有起身/变身无敌动画，建议填 2~6 秒，0 为立即开打", Type: "integer", Default: 0, Min: fptr(0), Max: fptr(30)},
						{
							Key: "level", Label: "副本难度等级（周本/部分副本）", Type: "select", Default: 80,
							Options: []OptionDef{
								{Value: 50, Label: "50 级"},
								{Value: 60, Label: "60 级"},
								{Value: 70, Label: "70 级"},
								{Value: 80, Label: "80 级（默认）"},
								{Value: 90, Label: "90 级"},
							},
						},
						{
							Key: "pickup", Label: "战后声骸拾取方式", Type: "select", Default: "yolo",
							Options: []OptionDef{
								{Value: "yolo", Label: "YOLO 视觉寻路吸收（推荐）"},
								{Value: "walk", Label: "直线前进寻路吸收"},
								{Value: "circle", Label: "原地绕圈拾取"},
							},
						},
					},
				},
				{
					ID:        "merge",
					Kind:      "merge",
					Title:     "声骸自动融合",
					Subtitle:  "100/100 弃置声骸批量融合或数据坞五合一",
					DefaultOn: true,
					Fields: []FieldDef{
						{
							Key: "mode", Label: "融合方式", Type: "select", Default: "discarded",
							Options: []OptionDef{
								{Value: "discarded", Label: "弃置声骸批量融合（100/100 自动清包）"},
								{Value: "five-to-one", Label: "数据坞按套装五合一融合"},
							},
						},
					},
				},
				{
					ID:        "enhance",
					Kind:      "enhance",
					Title:     "声骸自动强化与双暴筛选",
					Subtitle:  "自动强化并按双暴/有效词条筛选，出货自动暂停",
					DefaultOn: false,
					Fields: []FieldDef{
						{Key: "require_double_crit", Label: "要求双暴（暴击 + 暴伤）", Type: "boolean", Default: true},
						{Key: "valid_before_first_crit", Label: "出首暴前要求有效词条", Type: "boolean", Default: true},
						{Key: "first_must_be_valid", Label: "第一条副词条必须有效", Type: "boolean", Default: true},
						{Key: "min_combined_crit", Label: "最低双暴总分阈值", Type: "number", Default: 13.8, Min: fptr(0), Max: fptr(40), Step: fptr(0.1)},
						{Key: "min_first_crit", Label: "最低首暴分阈值", Type: "number", Default: 6.9, Min: fptr(0), Max: fptr(25), Step: fptr(0.1)},
						{Key: "min_valid_stats", Label: "最少有效词条数（0~5）", Type: "integer", Default: 3, Min: fptr(0), Max: fptr(5)},
						{Key: "pause_after_success", Label: "强化出货后自动暂停等待查看", Type: "boolean", Default: true},
					},
				},
				{
					ID:        "change",
					Kind:      "change",
					Title:     "0 级声骸主属性重构",
					Subtitle:  "需先在游戏内打开筛选好的声骸背包",
					DefaultOn: false,
					Fields: []FieldDef{
						{
							Key: "target_stat", Label: "目标主属性", Type: "select", Default: "暴击",
							Options: []OptionDef{
								{Value: "暴击", Label: "暴击"},
								{Value: "暴击伤害", Label: "暴击伤害"},
								{Value: "攻击", Label: "攻击"},
								{Value: "共鸣效率", Label: "共鸣效率"},
								{Value: "生命", Label: "生命"},
								{Value: "防御", Label: "防御"},
								{Value: "冷凝伤害加成", Label: "冷凝伤害加成"},
								{Value: "热熔伤害加成", Label: "热熔伤害加成"},
								{Value: "导电伤害加成", Label: "导电伤害加成"},
								{Value: "气动伤害加成", Label: "气动伤害加成"},
								{Value: "衍射伤害加成", Label: "衍射伤害加成"},
								{Value: "湮灭伤害加成", Label: "湮灭伤害加成"},
							},
						},
						{Key: "limit", Label: "最大重构次数（0 = 处理全部 0 级声骸）", Type: "integer", Default: 0, Min: fptr(0), Max: fptr(500)},
					},
				},
				{
					ID:        "galgame",
					Kind:      "galgame",
					Title:     "第二索拉：未名之梦",
					Subtitle:  "3.8 活动自动推周目、课程安排与奖励领取（需先打开活动首页或当前旅程）",
					DefaultOn: false,
					Fields:    []FieldDef{},
				},
				{
					ID:         "trigger",
					Kind:       "trigger",
					Title:      "常驻后台触发器",
					Subtitle:   "持续运行直到手动停止：跳过剧情 / 自动拾取 / 月卡登录 / 遇敌战斗",
					DefaultOn:  false,
					Continuous: true,
					Fields: []FieldDef{
						{Key: "skip_dialog", Label: "自动跳过剧情对话", Type: "boolean", Default: true},
						{Key: "auto_pick", Label: "自动拾取 F（含声骸白名单/防误触黑名单）", Type: "boolean", Default: true},
						{Key: "auto_login", Label: "自动登录与月卡弹窗处理", Type: "boolean", Default: true},
						{Key: "fast_travel", Label: "自动确认快速传送", Type: "boolean", Default: false},
						{Key: "auto_combat", Label: "遇敌自动接管 58 角色战斗", Type: "boolean", Default: false},
						{Key: "poll_ms", Label: "空转巡检间隔（毫秒）", Type: "integer", Default: 500, Min: fptr(100), Max: fptr(5000)},
					},
				},
			},
		},
	}
}

func DefaultWuWaTasks() []TaskState {
	schemas := DefaultSchemas()
	wuwa := schemas[0]
	tasks := make([]TaskState, 0, len(wuwa.Tasks))
	for _, ts := range wuwa.Tasks {
		params := map[string]any{}
		for _, f := range ts.Fields {
			params[f.Key] = f.Default
		}
		tasks = append(tasks, TaskState{
			ID:         ts.ID,
			Source:     "plugin",
			PluginTask: ts.ID,
			Title:      ts.Title,
			Subtitle:   ts.Subtitle,
			Enabled:    ts.DefaultOn,
			Params:     params,
		})
	}
	return tasks
}

func DefaultPersistedState() PersistedState {
	return PersistedState{
		Games:  []GameSpace{},
		Global: GlobalSettings{GlobalConfig: config.DefaultGlobalConfig()},
	}
}
