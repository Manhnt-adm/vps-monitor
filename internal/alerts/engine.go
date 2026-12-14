package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	alertConfigSettingKey = "alert_config"
	telegramQueueCap      = 64
	telegramSendTimeout   = 8 * time.Second
)

// DefaultAlertConfig returns the default global alert thresholds and notification settings.
func DefaultAlertConfig() protocol.AlertConfig {
	return protocol.AlertConfig{
		Enabled:         true,
		CPUThreshold:    90,
		RAMThreshold:    85,
		DiskThreshold:   85,
		SwapThreshold:   85,
		SustainSec:      30,
		CooldownMin:     15,
		RenewalWarnDays: 7,
	}
}

type conditionState struct {
	breachSince time.Time
	active      bool
	lastSentAt  time.Time
}

type nodeAlertState struct {
	conditions map[string]*conditionState
}

type telegramTask struct {
	botToken string
	chatID   string
	text     string
}

// Engine evaluates node telemetry against configured thresholds, persists alert events,
// and dispatches Telegram notifications with sustain, cooldown, and recovery tracking.
type Engine struct {
	st              *store.Store
	onEvent         func(protocol.AlertEvent)
	notifierFactory func(botToken, chatID string) Notifier

	mu        sync.Mutex
	cfg       protocol.AlertConfig
	hasConfig bool
	nodes     map[string]*nodeAlertState

	notifyCh     chan telegramTask
	workerCtx    context.Context
	workerCancel context.CancelFunc
	closeOnce    sync.Once
	wg           sync.WaitGroup
}

// NewEngine creates an Alert Engine backed by st and optional live event callback onEvent.
func NewEngine(st *store.Store, onEvent func(protocol.AlertEvent)) *Engine {
	workerCtx, workerCancel := context.WithCancel(context.Background())
	e := &Engine{
		st:      st,
		onEvent: onEvent,
		notifierFactory: func(botToken, chatID string) Notifier {
			return NewTelegramNotifier(botToken, chatID, nil)
		},
		nodes:        make(map[string]*nodeAlertState),
		notifyCh:     make(chan telegramTask, telegramQueueCap),
		workerCtx:    workerCtx,
		workerCancel: workerCancel,
	}
	e.wg.Add(1)
	go e.notifyWorker()
	return e
}

// Close stops the background Telegram notification worker and waits for it to exit.
func (e *Engine) Close() {
	e.closeOnce.Do(func() {
		e.workerCancel()
		e.wg.Wait()
	})
}

// RemoveNode deletes any tracked alert state for nodeID.
func (e *Engine) RemoveNode(nodeID string) {
	e.mu.Lock()
	delete(e.nodes, nodeID)
	e.mu.Unlock()
}

func (e *Engine) notifyWorker() {
	defer e.wg.Done()
	for {
		select {
		case <-e.workerCtx.Done():
			return
		case task := <-e.notifyCh:
			sendCtx, cancel := context.WithTimeout(e.workerCtx, telegramSendTimeout)
			e.mu.Lock()
			factory := e.notifierFactory
			e.mu.Unlock()

			notifier := factory(task.botToken, task.chatID)
			if err := notifier.Send(sendCtx, task.text); err != nil {
				log.Printf("[alerts] telegram send failed: %v", err)
			}
			cancel()
		}
	}
}

func (e *Engine) enqueueTelegram(botToken, chatID, text string) {
	select {
	case <-e.workerCtx.Done():
		return
	default:
	}

	select {
	case e.notifyCh <- telegramTask{botToken: botToken, chatID: chatID, text: text}:
	default:
		log.Printf("[alerts] telegram queue full (cap %d), dropping notification", cap(e.notifyCh))
	}
}

// SetNotifierFactory overrides the Notifier constructor (primarily for unit tests).
func (e *Engine) SetNotifierFactory(factory func(botToken, chatID string) Notifier) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if factory != nil {
		e.notifierFactory = factory
	}
}

// LoadConfig reads the alert configuration from the store, falling back to DefaultAlertConfig.
func (e *Engine) LoadConfig(ctx context.Context) (protocol.AlertConfig, error) {
	cfg := DefaultAlertConfig()
	if e.st == nil {
		e.mu.Lock()
		if e.hasConfig {
			cfg = e.cfg
		} else {
			e.cfg = cfg
			e.hasConfig = true
		}
		e.mu.Unlock()
		return cfg, nil
	}

	raw, ok, err := e.st.GetSetting(ctx, alertConfigSettingKey)
	if err != nil {
		return cfg, fmt.Errorf("load alert config: %w", err)
	}
	if ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return DefaultAlertConfig(), fmt.Errorf("decode alert config: %w", err)
		}
	}

	e.mu.Lock()
	e.cfg = cfg
	e.hasConfig = true
	e.mu.Unlock()

	return cfg, nil
}

// SaveConfig persists cfg to the store, preserving any existing TelegramBotToken ONLY when
// the incoming token is masked ("***"). An empty incoming token ("") clears the stored token.
func (e *Engine) SaveConfig(ctx context.Context, cfg protocol.AlertConfig) error {
	if cfg.TelegramBotToken == "***" {
		existing, err := e.LoadConfig(ctx)
		if err != nil {
			return err
		}
		cfg.TelegramBotToken = existing.TelegramBotToken
	}

	if e.st != nil {
		data, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("encode alert config: %w", err)
		}
		if err := e.st.SetSetting(ctx, alertConfigSettingKey, string(data)); err != nil {
			return fmt.Errorf("save alert config: %w", err)
		}
	}

	e.mu.Lock()
	e.cfg = cfg
	e.hasConfig = true
	e.mu.Unlock()

	return nil
}

// TestTelegram sends a verification message using the currently configured Telegram credentials.
func (e *Engine) TestTelegram(ctx context.Context) error {
	cfg, err := e.LoadConfig(ctx)
	if err != nil {
		return err
	}
	if cfg.TelegramBotToken == "" || cfg.TelegramChatID == "" {
		return errors.New("telegram bot token and chat id are required")
	}

	e.mu.Lock()
	factory := e.notifierFactory
	e.mu.Unlock()

	notifier := factory(cfg.TelegramBotToken, cfg.TelegramChatID)
	return notifier.Send(ctx, "✅ VPS Monitor: Kết nối Telegram Bot thành công!")
}

type conditionCheck struct {
	kind       string
	severity   string
	breached   bool
	canRecover bool
	sustain    time.Duration
	activeText string
	alertMsg   string
	recoverMsg string
}

type pendingNotification struct {
	event        protocol.AlertEvent
	telegramText string
}

// EvaluateNode evaluates a node's current state against alert rules, updates sustain/cooldown/recovery
// state, persists any triggered or resolved AlertEvents, and returns active Vietnamese alert labels
// for display on the node card.
func (e *Engine) EvaluateNode(ctx context.Context, node protocol.NodeView, now time.Time) []string {
	cfg := e.getOrLoadConfig(ctx)
	if !cfg.Enabled {
		e.mu.Lock()
		delete(e.nodes, node.ID)
		e.mu.Unlock()
		return nil
	}

	sustainDur := time.Duration(max(cfg.SustainSec, 0)) * time.Second
	checks := buildConditionChecks(node, cfg, now, sustainDur)
	return e.applyConditionChecks(ctx, node, cfg, checks, now)
}

// EvaluateRenewalAll evaluates renewal expiration warnings for all provided nodes
// (including offline nodes) using the current time.
func (e *Engine) EvaluateRenewalAll(ctx context.Context, nodes []protocol.NodeView) {
	cfg := e.getOrLoadConfig(ctx)
	if !cfg.Enabled {
		return
	}
	now := time.Now()
	for _, node := range nodes {
		chk := buildRenewalCheck(node, cfg, now)
		e.applyConditionChecks(ctx, node, cfg, []conditionCheck{chk}, now)
	}
}

func (e *Engine) applyConditionChecks(ctx context.Context, node protocol.NodeView, cfg protocol.AlertConfig, checks []conditionCheck, now time.Time) []string {
	nodeName := node.Name
	if nodeName == "" {
		nodeName = node.ID
	}
	cooldownDur := time.Duration(max(cfg.CooldownMin, 0)) * time.Minute

	e.mu.Lock()
	ns := e.nodes[node.ID]
	if ns == nil {
		ns = &nodeAlertState{conditions: make(map[string]*conditionState)}
		e.nodes[node.ID] = ns
	}

	var activeLabels []string
	var pending []pendingNotification

	for _, chk := range checks {
		cs := ns.conditions[chk.kind]
		if cs == nil {
			cs = &conditionState{}
			ns.conditions[chk.kind] = cs
		}

		if chk.breached {
			if cs.breachSince.IsZero() {
				cs.breachSince = now
			}
			if now.Sub(cs.breachSince) >= chk.sustain {
				cs.active = true
				activeLabels = append(activeLabels, chk.activeText)

				if cs.lastSentAt.IsZero() || now.Sub(cs.lastSentAt) >= cooldownDur {
					cs.lastSentAt = now
					ev := protocol.AlertEvent{
						NodeID:    node.ID,
						NodeName:  nodeName,
						Kind:      chk.kind,
						Severity:  chk.severity,
						Message:   chk.alertMsg,
						Resolved:  false,
						CreatedAt: now.Unix(),
					}
					tgText := fmt.Sprintf("🚨 [%s] %s", nodeName, chk.alertMsg)
					pending = append(pending, pendingNotification{event: ev, telegramText: tgText})
				}
			}
		} else if chk.canRecover {
			cs.breachSince = time.Time{}
			if cs.active {
				cs.active = false
				cs.lastSentAt = time.Time{}
				ev := protocol.AlertEvent{
					NodeID:    node.ID,
					NodeName:  nodeName,
					Kind:      chk.kind,
					Severity:  "info",
					Message:   chk.recoverMsg,
					Resolved:  true,
					CreatedAt: now.Unix(),
				}
				tgText := fmt.Sprintf("✅ [%s] Khôi phục: %s", nodeName, chk.recoverMsg)
				pending = append(pending, pendingNotification{event: ev, telegramText: tgText})
			}
		} else if cs.active {
			// Node is offline while a resource alert was active: keep label suppressed or clear?
			// Resource alerts pause while offline so we don't emit false recoveries on stale metrics.
		}
	}

	onEvent := e.onEvent
	e.mu.Unlock()

	sendTelegram := cfg.TelegramEnabled && cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" && len(pending) > 0

	for _, item := range pending {
		ev := item.event
		if e.st != nil {
			if id, err := e.st.InsertAlertEvent(ctx, ev); err == nil {
				ev.ID = id
			}
		}
		if onEvent != nil {
			onEvent(ev)
		}
		if sendTelegram {
			e.enqueueTelegram(cfg.TelegramBotToken, cfg.TelegramChatID, item.telegramText)
		}
	}

	return activeLabels
}

func (e *Engine) getOrLoadConfig(ctx context.Context) protocol.AlertConfig {
	e.mu.Lock()
	if e.hasConfig {
		cfg := e.cfg
		e.mu.Unlock()
		return cfg
	}
	e.mu.Unlock()

	cfg, err := e.LoadConfig(ctx)
	if err != nil {
		return DefaultAlertConfig()
	}
	return cfg
}

func buildConditionChecks(node protocol.NodeView, cfg protocol.AlertConfig, now time.Time, sustainDur time.Duration) []conditionCheck {
	checks := make([]conditionCheck, 0, 6)

	// 1. Offline check (immediate on offline state, no sustain delay)
	checks = append(checks, conditionCheck{
		kind:       "offline",
		severity:   "critical",
		breached:   !node.Online,
		canRecover: node.Online,
		sustain:    0,
		activeText: "Máy ngoại tuyến",
		alertMsg:   "Máy ngoại tuyến",
		recoverMsg: "Máy đã trực tuyến trở lại",
	})

	// 2. Resource checks (only when online and metrics are available)
	hasMetrics := node.Online && node.Metrics != nil
	var cpuPct float64
	if hasMetrics {
		cpuPct = node.Metrics.CPUPercent
	}
	checks = append(checks, conditionCheck{
		kind:       "cpu",
		severity:   "warning",
		breached:   hasMetrics && cfg.CPUThreshold > 0 && cpuPct >= cfg.CPUThreshold,
		canRecover: hasMetrics && (cfg.CPUThreshold <= 0 || cpuPct < cfg.CPUThreshold),
		sustain:    sustainDur,
		activeText: fmt.Sprintf("CPU cao (%.0f%%)", cpuPct),
		alertMsg:   fmt.Sprintf("CPU cao (%.0f%%)", cpuPct),
		recoverMsg: fmt.Sprintf("CPU đã trở lại bình thường (%.0f%%)", cpuPct),
	})

	hasRAM := hasMetrics && node.Host != nil && node.Host.MemTotalBytes > 0
	var ramPct float64
	if hasRAM {
		ramPct = float64(node.Metrics.MemUsedBytes) / float64(node.Host.MemTotalBytes) * 100
	}
	checks = append(checks, conditionCheck{
		kind:       "ram",
		severity:   "warning",
		breached:   hasRAM && cfg.RAMThreshold > 0 && ramPct >= cfg.RAMThreshold,
		canRecover: hasRAM && (cfg.RAMThreshold <= 0 || ramPct < cfg.RAMThreshold),
		sustain:    sustainDur,
		activeText: fmt.Sprintf("RAM cao (%.0f%%)", ramPct),
		alertMsg:   fmt.Sprintf("RAM cao (%.0f%%)", ramPct),
		recoverMsg: fmt.Sprintf("RAM đã trở lại bình thường (%.0f%%)", ramPct),
	})

	hasDisk := hasMetrics && node.Host != nil && node.Host.DiskTotalBytes > 0
	var diskPct float64
	if hasDisk {
		diskPct = float64(node.Metrics.DiskUsedBytes) / float64(node.Host.DiskTotalBytes) * 100
	}
	checks = append(checks, conditionCheck{
		kind:       "disk",
		severity:   "warning",
		breached:   hasDisk && cfg.DiskThreshold > 0 && diskPct >= cfg.DiskThreshold,
		canRecover: hasDisk && (cfg.DiskThreshold <= 0 || diskPct < cfg.DiskThreshold),
		sustain:    sustainDur,
		activeText: fmt.Sprintf("Ổ đĩa cao (%.0f%%)", diskPct),
		alertMsg:   fmt.Sprintf("Ổ đĩa cao (%.0f%%)", diskPct),
		recoverMsg: fmt.Sprintf("Ổ đĩa đã trở lại bình thường (%.0f%%)", diskPct),
	})

	hasSwap := hasMetrics && node.Host != nil && node.Host.SwapTotalBytes > 0
	var swapPct float64
	if hasSwap {
		swapPct = float64(node.Metrics.SwapUsedBytes) / float64(node.Host.SwapTotalBytes) * 100
	}
	checks = append(checks, conditionCheck{
		kind:       "swap",
		severity:   "warning",
		breached:   hasSwap && cfg.SwapThreshold > 0 && swapPct >= cfg.SwapThreshold,
		canRecover: hasSwap && (cfg.SwapThreshold <= 0 || swapPct < cfg.SwapThreshold),
		sustain:    sustainDur,
		activeText: fmt.Sprintf("Swap cao (%.0f%%)", swapPct),
		alertMsg:   fmt.Sprintf("Swap cao (%.0f%%)", swapPct),
		recoverMsg: fmt.Sprintf("Swap đã trở lại bình thường (%.0f%%)", swapPct),
	})

	// 3. Renewal warning check
	checks = append(checks, buildRenewalCheck(node, cfg, now))

	return checks
}

func buildRenewalCheck(node protocol.NodeView, cfg protocol.AlertConfig, now time.Time) conditionCheck {
	renewalWarn := false
	var renewalLabel string
	if cfg.RenewalWarnDays > 0 && node.ExpiresAt > 0 {
		remainingSec := node.ExpiresAt - now.Unix()
		if remainingSec <= int64(cfg.RenewalWarnDays)*86400 {
			renewalWarn = true
			if remainingSec <= 0 {
				renewalLabel = "Đã hết hạn gia hạn"
			} else {
				days := int(math.Ceil(float64(remainingSec) / 86400.0))
				renewalLabel = fmt.Sprintf("Sắp hết hạn trong %d ngày", days)
			}
		}
	}
	return conditionCheck{
		kind:       "renewal",
		severity:   "warning",
		breached:   renewalWarn,
		canRecover: !renewalWarn,
		sustain:    0,
		activeText: renewalLabel,
		alertMsg:   renewalLabel,
		recoverMsg: "Đã gia hạn VPS",
	}
}
