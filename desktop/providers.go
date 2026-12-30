package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/components/action"
	"github.com/QinYangWang/brus/components/display"
	"github.com/QinYangWang/brus/components/field"
	"github.com/QinYangWang/brus/components/layout"
	"github.com/QinYangWang/brus/components/lucide"
	"github.com/QinYangWang/brus/components/overlay"
	"github.com/QinYangWang/brus/components/theme"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

var (
	providerDotsIcon  = lucide.MoreHorizontal
	providerHelpIcon  = lucide.HelpCircle
	providerGlobeIcon = lucide.Globe
	providerCheckIcon = lucide.Check
)

// Brus-owned provider presets for API keys (Magpie is only one of them).
type apiPreset struct {
	Name    string
	BaseURL string
	API     string
	KeyHint string
}

var apiPresets = []apiPreset{
	{"OpenAI", "https://api.openai.com/v1", "chat", "sk-..."},
	{"Anthropic", "https://api.anthropic.com", "anthropic", "sk-ant-..."},
	{"DeepSeek", "https://api.deepseek.com/v1", "chat", "sk-..."},
	{"OpenRouter", "https://openrouter.ai/api/v1", "chat", "sk-or-..."},
	{"Google Gemini", "https://generativelanguage.googleapis.com/v1beta/openai", "chat", "AIza..."},
	{"Google Gemini Native", "https://generativelanguage.googleapis.com/v1beta", "gemini", "AIza..."},
	{"xAI", "https://api.x.ai/v1", "chat", "xai-..."},
	{"Kimi", "https://api.moonshot.ai/v1", "chat", "sk-..."},
	{"Zhipu GLM", "https://open.bigmodel.cn/api/paas/v4", "chat", "..."},
	{"SiliconFlow", "https://api.siliconflow.cn/v1", "chat", "sk-..."},
	{"Ollama (Local)", "http://127.0.0.1:11434/v1", "chat", "local-no-key"},
	{"magpie (Local)", "http://127.0.0.1:3425/v1", "chat", "e.g. magpie"},
	{"Custom OpenAI compatible", "", "chat", "sk-..."},
}

var (
	providerAPIKinds  = []string{"chat", "responses", "anthropic", "gemini", "azure"}
	providerAPILabels = []string{"Chat Completions", "Responses", "Anthropic", "Google Gemini", "Azure Responses"}
)

func providerAPIIndex(kind string) int {
	for i, k := range providerAPIKinds {
		if k == kind {
			return i
		}
	}
	return 0
}

func providerAPIKindAt(index int) string {
	if index < 0 || index >= len(providerAPIKinds) {
		return "chat"
	}
	return providerAPIKinds[index]
}

func providerBaseURLPlaceholder(kind string) string {
	switch kind {
	case "gemini":
		return "https://generativelanguage.googleapis.com/v1beta"
	case "azure":
		return "https://my-resource.openai.azure.com/openai/deployments/my-deploy/responses?api-version=2025-04-01-preview"
	default:
		return "https://api.example.com/v1"
	}
}

func providerBaseURLLabelKey(kind string) string {
	if kind == "azure" {
		return "endpointURLAzure"
	}
	return "endpointURL"
}

type providersUIState struct {
	loaded            bool
	loading           bool
	items             []durable.ProviderSpec
	catalog           []durable.SubscriptionCatalogItem
	popoverOpen       bool
	popoverQuery      string
	mode              string // "", "subscription", "api"
	selectedSub       string
	selectedPreset    int
	token             string
	login             *durable.ProviderLogin
	loginPaste        string
	customVals        map[string]string
	providerError     string
	providerNotice    string
	helpOpen          bool
	modelDrop         map[string]*components.ModelDropdownState
	formDrop          *components.ModelDropdownState
	formModels        []string // selected model IDs in the add-provider form
	formModelsAvail   []string // fetched candidate model IDs for the dropdown
	formModelInput    string
	formModelInputSig *ui.Signal[string]

	popoverOpenSig  *ui.Signal[bool]
	popoverQuerySig *ui.Signal[string]
	tokenSig        *ui.Signal[string]
	pasteSig        *ui.Signal[string]
	bound           bool
}

func (p *providersUIState) init() {
	if p.popoverOpenSig == nil {
		p.popoverOpenSig = ui.NewSignal(p.popoverOpen)
	}
	if p.popoverQuerySig == nil {
		p.popoverQuerySig = ui.NewSignal(p.popoverQuery)
	}
	if p.tokenSig == nil {
		p.tokenSig = ui.NewSignal(p.token)
	}
	if p.pasteSig == nil {
		p.pasteSig = ui.NewSignal(p.loginPaste)
	}
	if p.formModelInputSig == nil {
		p.formModelInputSig = ui.NewSignal(p.formModelInput)
	}
}

func (p *providersUIState) sync() {
	p.init()
	setSig(p.popoverOpenSig, p.popoverOpen)
	setSig(p.popoverQuerySig, p.popoverQuery)
	setSig(p.tokenSig, p.token)
	setSig(p.pasteSig, p.loginPaste)
	setSig(p.formModelInputSig, p.formModelInput)
}

func (p *providersUIState) bind() {
	p.init()
	if p.bound {
		return
	}
	p.bound = true
	ui.Watch(p.popoverOpenSig.Get, func(v, _ bool) { p.popoverOpen = v })
	ui.Watch(p.popoverQuerySig.Get, func(v, _ string) { p.popoverQuery = v })
	ui.Watch(p.tokenSig.Get, func(v, _ string) { p.token = v })
	ui.Watch(p.pasteSig.Get, func(v, _ string) { p.loginPaste = v })
	ui.Watch(p.formModelInputSig.Get, func(v, _ string) { p.formModelInput = v })
}

func (a *app) providerClient() client.ProvidersClient {
	if a.c == nil {
		return nil
	}
	pc, _ := a.c.(client.ProvidersClient)
	return pc
}

func (a *app) ensureProvidersLoaded() {
	if a.prov.loaded || a.prov.loading {
		return
	}
	pc := a.providerClient()
	if pc == nil || a.ctx == nil || a.dispatch == nil {
		return
	}
	a.prov.loading = true
	ctx := a.ctx
	go func() {
		items, err := pc.Providers(ctx)
		catalog, _ := pc.SubscriptionCatalog(ctx)
		a.dispatch(func() {
			a.prov.loading = false
			a.prov.loaded = true
			if err != nil {
				a.prov.providerError = err.Error()
				a.bump()
				return
			}
			a.prov.items = items
			if len(catalog) > 0 {
				a.prov.catalog = catalog
			}
			a.bump()
		})
	}()
}

func (a *app) refreshProvidersNow() {
	pc := a.providerClient()
	if pc == nil {
		return
	}
	items, err := pc.Providers(a.ctx)
	catalog, _ := pc.SubscriptionCatalog(a.ctx)
	a.prov.loaded = true
	if err != nil {
		a.prov.providerError = err.Error()
		a.bump()
		return
	}
	a.prov.items = items
	if len(catalog) > 0 {
		a.prov.catalog = catalog
	}
	a.bump()
	a.load(a.snap.Session.ID, "", nil)
}

func (a *app) runProviderTask(work func(client.ProvidersClient) (string, error)) {
	pc := a.providerClient()
	if pc == nil || a.prov.loading {
		return
	}
	a.prov.loading = true
	a.prov.providerError = ""
	a.prov.providerNotice = ""
	a.bump()
	go func() {
		msg, err := work(pc)
		a.dispatch(func() {
			a.prov.loading = false
			if err != nil {
				a.prov.providerError = err.Error()
				a.bump()
				return
			}
			a.prov.providerNotice = msg
			a.refreshProvidersNow()
		})
	}()
}

func (a *app) openSubscriptionForm(key string) {
	a.prov.popoverOpen = false
	a.prov.mode = "subscription"
	a.prov.selectedSub = key
	a.prov.token = ""
	a.prov.login = nil
	a.prov.loginPaste = ""
	a.prov.providerError = ""
	a.prov.providerNotice = ""
	a.syncState()
}

func providerBrandKey(p durable.ProviderSpec) string {
	if p.SubType != "" {
		return p.SubType
	}
	return p.Name + " " + p.BaseURL
}

func (a *app) presetLabel(p apiPreset) string {
	switch p.Name {
	case "Ollama (Local)":
		return a.tr("presetOllama")
	case "magpie (Local)":
		return a.tr("presetMagpie")
	case "Custom OpenAI compatible":
		return a.tr("presetCustom")
	case "Zhipu GLM":
		return a.tr("presetGLM")
	case "SiliconFlow":
		return a.tr("presetSilicon")
	default:
		return p.Name
	}
}

func (a *app) presetKeyHint(p apiPreset) string {
	switch p.KeyHint {
	case "local-no-key":
		return a.tr("presetOllamaHint")
	case "e.g. magpie":
		return a.tr("presetMagpieHint")
	default:
		return p.KeyHint
	}
}

func (a *app) modelDropdownText() *components.ModelDropdownText {
	return &components.ModelDropdownText{
		SelectModels:      a.tr("ddSelectModels"),
		SelectedCountFmt:  a.tr("ddSelectedCountFmt"),
		SearchPlaceholder: a.tr("ddSearchPlaceholder"),
		SearchSuffix:      a.tr("ddSearchSuffix"),
		SelectAllLabel:    a.tr("ddSelectAllLabel"),
		SelectAll:         a.tr("ddSelectAll"),
		ClearLabel:        a.tr("ddClearLabel"),
		Clear:             a.tr("ddClear"),
		EmptyText:         a.tr("ddEmpty"),
		ScrollUp:          a.tr("scrollUp"),
		ScrollDown:        a.tr("scrollDown"),
	}
}

func (a *app) renderProviderSettings() {
	a.init()
	a.bindSignals()
	a.ensureProvidersLoaded()
	title := a.tr("pageProviders")
	onProvidersPage := canonicalPage(a.page) == "providers"
	if onProvidersPage {
		layout.SettingsIntro(a.tr("provIntro"))
		title = a.tr("modelServices")
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Margin(14, 0, 0, 0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			display.Text(title).Style(style.FontSize(13.5), style.FontWeight(style.Semibold), style.Grow(1))
			ui.Show(func() bool { a.rev.Get(); return a.prov.mode == "" }, func() {
				components.ProviderPopover(a.tr("addProvider"), a.tr("searchProvider"), a.prov.popoverOpenSig, a.prov.popoverQuerySig, func(next bool) {
					a.prov.popoverOpen = next
					setSig(a.prov.popoverOpenSig, next)
				}, func() {
					layout.ScrollAreaMax(360).Children(func() {
						ui.Dynamic(func() {
							a.rev.Get()
							query := a.prov.popoverQuerySig.Get()
							ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
								subHeader := false
								apiHeader := false
								for _, cat := range a.prov.catalog {
									cat := cat
									if !matches(cat.Name, query) {
										continue
									}
									if !subHeader {
										display.Text(a.tr("subscription")).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(style.Palette.TextMuted), style.Padding(6, 8, 4, 8))
										subHeader = true
									}
									item := overlay.MenuItem(cat.Name, "sub:"+cat.Key)
									item.Children(func() {
										components.ProviderBrandIcon(cat.Key, 16, style.Palette.Text)
										display.Text(cat.Name).Style(style.FontSize(13.5), style.TextColor(style.Palette.Text))
									})
									item.OnClick(func() { a.openSubscriptionForm(cat.Key) })
								}
								for i, preset := range apiPresets {
									i, preset := i, preset
									label := a.presetLabel(preset)
									if !matches(label, query) && !matches(preset.Name, query) {
										continue
									}
									if !apiHeader {
										display.Text(a.tr("apiKeySection")).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(style.Palette.TextMuted), style.Padding(6, 8, 4, 8))
										apiHeader = true
									}
									item := overlay.MenuItem(label, "api:"+preset.Name)
									item.Children(func() {
										components.ProviderBrandIcon(preset.Name+" "+preset.BaseURL, 16, style.Palette.Text)
										display.Text(label).Style(style.FontSize(13.5), style.TextColor(style.Palette.Text))
									})
									item.OnClick(func() {
										a.prov.popoverOpen = false
										a.prov.mode = "api"
										a.prov.selectedPreset = i
										a.prov.providerError = ""
										a.prov.formModels = nil
										a.prov.formModelsAvail = nil
										a.prov.formModelInput = ""
										setSig(a.prov.formModelInputSig, "")
										a.syncState()
									})
								}
							})
						})
					})
				})
				helpBtn := action.IconButton(providerHelpIcon, a.tr("providerHelp"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("providerHelp")})
				helpBtn.OnClick(func() {
					a.prov.helpOpen = !a.prov.helpOpen
					a.bump()
				})
			})
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.prov.helpOpen
		}, func() {
			layout.SettingsGroup(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(5)).Children(func() {
					display.Text(a.tr("providerHelp1")).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text))
					display.TextMuted(a.tr("providerHelp2"))
				})
			})
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.prov.providerNotice != ""
		}, func() {
			ui.Dynamic(func() {
				a.rev.Get()
				layout.SettingsGroup(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Padding(5, 6, 5, 14)).Children(func() {
						layout.StatusDot(style.Palette.Success)
						display.Text(func() string { a.rev.Get(); return a.prov.providerNotice }).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
						action.IconButton(lucide.Close, a.tr("dismissClose"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).OnClick(func() {
							a.prov.providerNotice = ""
							a.bump()
						})
					})
				})
			})
		})
		ui.Show(func() bool {
			a.rev.Get()
			return a.prov.providerError != ""
		}, func() {
			ui.Dynamic(func() {
				a.rev.Get()
				layout.SettingsGroup(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Padding(5, 6, 5, 14)).Children(func() {
						layout.StatusDot(style.Palette.Danger)
						display.Text(func() string { a.rev.Get(); return a.prov.providerError }).Selectable().Style(style.FontSize(12.5), style.TextColor(style.Palette.Danger), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
						action.IconButton(lucide.Close, a.tr("dismissClose"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeIconSM}).OnClick(func() {
							a.prov.providerError = ""
							a.bump()
						})
					})
				})
			})
		})
		formKey := ui.NewMemo(func() string {
			a.rev.Get()
			return fmt.Sprintf("%s:%s:%d:%s", a.prov.mode, a.prov.selectedSub, a.prov.selectedPreset, a.locale())
		})
		ui.DynamicOn(formKey.Get, func(string) {
			if a.prov.mode != "" {
				a.renderProviderForm()
				return
			}
			layout.SettingsGroup(func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if len(a.prov.items) == 0 {
						message := a.tr("noProviders")
						if a.prov.loading {
							message = a.tr("loadingProviders")
						}
						display.Text(message).Style(style.Padding(16, 14), style.FontSize(13), style.TextColor(style.Palette.TextMuted))
						return
					}
					for i, p := range a.prov.items {
						i, p := i, p
						if i > 0 {
							layout.SettingsDivider(false)
						}
						ui.Row().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(12), style.Align(style.Center)).Children(func() {
							components.ProviderBadge(providerBrandKey(p), 36, 20)
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								display.Text(p.Name).Tooltip(p.Name).Style(style.FontSize(14), style.FontWeight(style.Medium), style.TextColor(style.Palette.Text), style.MaxLines(1), style.Ellipsis("…"))
								sub := p.Detail
								if p.Email != "" {
									sub = p.Email
								}
								if sub != "" {
									display.Text(sub).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxLines(1), style.Ellipsis("…"))
								}
							})
							ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
								if p.QuotaPct > 0 {
									display.Textf("%d%%", p.QuotaPct).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(style.Palette.TextMuted))
								}
								opts := p.AvailableModels
								if len(opts) == 0 {
									opts = p.Models
								}
								var st *components.ModelDropdownState
								if len(opts) > 0 {
									if a.prov.modelDrop == nil {
										a.prov.modelDrop = map[string]*components.ModelDropdownState{}
									}
									st = a.prov.modelDrop[p.ID]
									if st == nil {
										st = &components.ModelDropdownState{}
										a.prov.modelDrop[p.ID] = st
									}
									st.Text = a.modelDropdownText()
									pid := p.ID
									pname := p.Name
									components.ModelDropdown(a.tr("modelsListPrefix")+p.Name, opts, p.Models, st, false, a.prov.loading, func(next []string) {
										if len(next) == 0 {
											a.prov.providerNotice = a.tr("keepOneModel")
											a.bump()
											return
										}
										updatedMsg := a.trf("updatedModelsFmt", pname, len(next))
										a.runProviderTask(func(pc client.ProvidersClient) (string, error) {
											_, err := pc.SetProviderModels(context.Background(), pid, next)
											if err != nil {
												return "", err
											}
											return updatedMsg, nil
										})
									}, providerBrandKey(p))
								}
								menuBtn := action.IconButton(providerDotsIcon, a.tr("providerMenuPrefix")+p.Name, action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD, Tooltip: a.tr("moreActions")})
								menuBtn.Menu(func(m *ui.Menu) {
									overlay.StyleMenu(m)
									m.Item(a.tr("viewModels")).OnClick(func() {
										if len(opts) > 0 && st != nil && st.Open != nil {
											a.prov.providerNotice = ""
											a.bump()
											st.Open.Set(true)
										} else {
											a.prov.providerNotice = p.Name + a.tr("noRegModels")
											a.bump()
										}
									})
									m.Item(a.tr("deleteProvider")).OnClick(func() {
										deletedMsg := a.tr("deletedProvider") + p.Name
										a.runProviderTask(func(pc client.ProvidersClient) (string, error) {
											_, err := pc.RemoveProvider(context.Background(), p.ID)
											return deletedMsg, err
										})
									})
								})
							})
						})
					}
				})
			})
		})
	})
}

func (a *app) renderProviderForm() {
	layout.SettingsGroup(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				title := a.tr("addAPIProvider")
				brandKey := ""
				if a.prov.mode == "subscription" {
					title = a.tr("addSubPrefix") + subCatalogName(a.prov.catalog, a.prov.selectedSub)
					brandKey = a.prov.selectedSub
				} else {
					idx := max(0, min(a.prov.selectedPreset, len(apiPresets)-1))
					brandKey = apiPresets[idx].Name + " " + apiPresets[idx].BaseURL
				}
				components.ProviderBadge(brandKey, 32, 18)
				display.Text(title).Style(style.FontSize(15), style.FontWeight(style.Semibold), style.TextColor(style.Palette.Text), style.Grow(1))
				action.IconButton(lucide.Close, a.tr("closeForm"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeMD}).OnClick(func() {
					a.prov.mode = ""
					a.prov.providerError = ""
					a.bump()
				})
			})
			if a.prov.mode == "subscription" {
				a.renderSubscriptionFormBody()
				return
			}
			if a.prov.selectedPreset < 0 || a.prov.selectedPreset >= len(apiPresets) {
				a.prov.selectedPreset = 0
			}
			names := make([]string, len(apiPresets))
			for i, p := range apiPresets {
				names[i] = a.presetLabel(p)
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				display.Text(a.tr("providerPreset")).Style(style.FontSize(13), style.FontWeight(style.Medium), style.TextColor(style.Palette.Text), style.Grow(1))
				field.Select(a.tr("selectPreset"), a.presetLabel(apiPresets[a.prov.selectedPreset]), names, 200, func(i int) {
					a.prov.selectedPreset = i
					a.prov.formModels = nil
					a.prov.formModelsAvail = nil
					a.prov.formModelInput = ""
					setSig(a.prov.formModelInputSig, "")
					a.bump()
				})
			})

			fieldLabel := func(text string) {
				display.Text(text).Style(style.FontSize(12.5), style.FontWeight(style.Medium), style.TextColor(style.Palette.TextMuted))
			}

			preset := apiPresets[a.prov.selectedPreset]
			apiKind := a.providerCustomValue("api", a.prov.selectedPreset, preset.API)
			apiIdx := providerAPIIndex(apiKind)
			apiIdxSig := ui.NewSignal(apiIdx)
			baseSig := ui.NewSignal(a.providerCustomValue("base", a.prov.selectedPreset, preset.BaseURL))
			ui.Watch(baseSig.Get, func(v, prev string) {
				if v != prev {
					a.setProviderCustomValue("base", a.prov.selectedPreset, v)
				}
			})
			ui.DynamicOn(apiIdxSig.Get, func(idx int) {
				kind := providerAPIKindAt(idx)
				label := a.tr(providerBaseURLLabelKey(kind))
				fieldLabel(label)
				field.Input(baseSig, label, field.InputProps{Placeholder: providerBaseURLPlaceholder(kind)})
			})
			ui.Watch(apiIdxSig.Get, func(v, prev int) {
				if v != prev && v >= 0 && v < len(providerAPIKinds) {
					a.setProviderCustomValue("api", a.prov.selectedPreset, providerAPIKindAt(v))
				}
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				display.Text(a.tr("apiProtocol")).Style(style.FontSize(13), style.FontWeight(style.Medium), style.TextColor(style.Palette.Text), style.Grow(1))
				action.SegmentedControl(apiIdxSig, slices.Clone(providerAPILabels), nil).Label(a.tr("apiProtocol"))
			})

			fieldLabel(a.tr("apiKey"))
			field.PasswordInput(a.prov.tokenSig, a.tr("apiKey"), field.InputProps{Placeholder: a.presetKeyHint(preset)})

			fieldLabel(a.tr("modelsFormLabel"))
			addManualModel := func() {
				v := strings.TrimSpace(a.prov.formModelInputSig.Peek())
				if v == "" {
					return
				}
				if !slices.Contains(a.prov.formModels, v) {
					a.prov.formModels = append(a.prov.formModels, v)
				}
				if !slices.Contains(a.prov.formModelsAvail, v) {
					a.prov.formModelsAvail = append(a.prov.formModelsAvail, v)
				}
				a.prov.formModelInput = ""
				setSig(a.prov.formModelInputSig, "")
				a.bump()
			}
			ui.Dynamic(func() {
				a.rev.Get()
				opts := a.prov.formModelsAvail
				if len(opts) == 0 {
					opts = a.prov.formModels
				}
				drop := a.formModelDropState()
				drop.Text = a.modelDropdownText()
				components.ModelDropdown(a.tr("selectModelsEnable"), opts, a.prov.formModels, drop, false, a.prov.loading, func(next []string) {
					a.prov.formModels = next
					a.bump()
				}, preset.Name+" "+preset.BaseURL)
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				manual := field.Input(a.prov.formModelInputSig, a.tr("manualModelLabel"), field.InputProps{Placeholder: a.tr("manualModelPlaceholder")})
				manual.Style(style.Grow(1), style.MinWidth(0))
				manual.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						addManualModel()
						return true
					}
					return false
				})
				addBtn := action.Button(a.tr("addModel"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Style(style.Background(theme.Colors.ComponentOnContainerStrong), theme.ShadowDefault).Disabled(func() bool {
					a.rev.Get()
					return a.prov.loading || strings.TrimSpace(a.prov.formModelInputSig.Get()) == ""
				})
				addBtn.OnClick(addManualModel)
			})
			ui.Dynamic(func() {
				a.rev.Get()
				components.ModelChips(a.prov.formModels, a.tr("removePrefix"), func(idx int) {
					if idx < 0 || idx >= len(a.prov.formModels) {
						return
					}
					next := append([]string(nil), a.prov.formModels[:idx]...)
					a.prov.formModels = append(next, a.prov.formModels[idx+1:]...)
					a.bump()
				})
			})
			display.Text(a.tr("leaveEmptyFetch")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))

			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
				pull := action.Button(a.tr("fetchModels"), action.ButtonProps{Variant: action.Transparent, Size: action.SizeLG}).Style(style.Background(theme.Colors.ComponentOnContainerStrong), theme.ShadowDefault).Disabled(func() bool {
					a.rev.Get()
					return a.prov.loading
				})
				pull.OnClick(func() {
					baseURL := baseSig.Peek()
					key := a.prov.tokenSig.Peek()
					go func() {
						pc := a.providerClient()
						if pc == nil {
							return
						}
						models, err := pc.FetchProviderModels(context.Background(), baseURL, key)
						a.dispatch(func() {
							if err != nil {
								a.prov.providerError = err.Error()
								a.bump()
								return
							}
							a.prov.formModelsAvail = models
							a.prov.formModels = append([]string(nil), models...)
							a.prov.providerNotice = a.trf("fetchedModelsFmt", len(models))
							a.bump()
						})
					}()
				})

				canSubmit := func() bool {
					a.rev.Get()
					return !a.prov.loading && strings.TrimSpace(baseSig.Get()) != ""
				}
				btn := action.Button(a.tr("saveProvider"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(func() bool { return !canSubmit() })
				btn.OnClick(func() {
					baseURL := baseSig.Peek()
					apiKind := a.providerCustomValue("api", a.prov.selectedPreset, preset.API)
					models := append([]string(nil), a.prov.formModels...)
					in := durable.ProviderInput{Name: preset.Name, Kind: "api", API: apiKind, BaseURL: baseURL, Key: a.prov.tokenSig.Peek(), Models: models}
					addedMsg := a.trf("addedProviderFmt", in.Name)
					a.runProviderTask(func(pc client.ProvidersClient) (string, error) {
						_, err := pc.AddProvider(context.Background(), in)
						return addedMsg, err
					})
					a.prov.token = ""
					setSig(a.prov.tokenSig, "")
				})
			})
		})
	})
}

func (a *app) providerCustomValue(kind string, idx int, def string) string {
	if a.prov.customVals == nil {
		return def
	}
	if v, ok := a.prov.customVals[fmt.Sprintf("%s:%d", kind, idx)]; ok {
		return v
	}
	return def
}

func (a *app) setProviderCustomValue(kind string, idx int, val string) {
	if a.prov.customVals == nil {
		a.prov.customVals = map[string]string{}
	}
	a.prov.customVals[fmt.Sprintf("%s:%d", kind, idx)] = val
}

func (a *app) formModelDropState() *components.ModelDropdownState {
	if a.prov.formDrop == nil {
		a.prov.formDrop = &components.ModelDropdownState{}
	}
	return a.prov.formDrop
}

func subCatalogName(catalog []durable.SubscriptionCatalogItem, key string) string {
	for _, it := range catalog {
		if it.Key == key {
			return it.Name
		}
	}
	return key
}

func (a *app) renderSubscriptionFormBody() {
	cat := a.prov.selectedSub
	ui.Dynamic(func() {
		a.rev.Get()
		if a.prov.login != nil {
			l := a.prov.login
			layout.Card(layout.CardProps{Surface: layout.CardContainer, Flat: true}).Style(style.Padding(14), style.Gap(10)).Children(func() {
				switch l.Status {
				case "done":
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						display.Icon(providerCheckIcon, 16).Style(style.TextColor(style.Palette.Success))
						display.Text(a.tr("subLoginOK")).Style(style.FontSize(13), style.TextColor(style.Palette.Success))
					})
				case "error":
					display.Text(l.Message).Style(style.FontSize(12.5), style.TextColor(style.Palette.Danger)).Selectable()
				default:
					display.Text(a.tr("waitingLogin")).Style(style.FontSize(13), style.FontWeight(style.Bold))
					if l.UserCode != "" {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							display.Text(a.tr("deviceCodePrefix")+l.UserCode).Style(style.FontSize(15), style.FontWeight(style.Bold)).Selectable()
							action.Button(a.tr("copyDeviceCode"), action.ButtonProps{Variant: action.Secondary, Size: action.SizeMD}).OnClick(func() {
								_ = writeClipboardText(l.UserCode)
							})
						})
					}
					if l.URL != "" {
						display.Text(l.URL).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.MaxLines(3), style.Ellipsis("…")).Selectable()
						ui.Row().Style(style.Gap(8)).Children(func() {
							b := action.Button(a.tr("openBrowserLogin"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.prov.loading)
							b.OnClick(func() {
								urlStr := l.URL
								go func() { _ = mygo.Shell.OpenExternal(urlStr) }()
							})
							if l.Auth == "device" {
								display.Text(a.tr("autoCompleteHint")).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
							}
						})
					}
				}
				display.Text(l.Hint).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			})
			if l.Status == "pending" && l.Auth == "oauth-pkce" {
				display.TextMuted(a.tr("pasteAuthURL"))
				field.Input(a.prov.pasteSig, a.tr("pasteAuthURL"), field.InputProps{Placeholder: a.tr("pasteAuthURLPh")})
				sub := action.Button(a.tr("completeLogin"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(func() bool {
					a.rev.Get()
					return strings.TrimSpace(a.prov.pasteSig.Get()) == "" || a.prov.loading
				})
				sub.OnClick(func() {
					pc := a.providerClient()
					id := l.ID
					pasted := a.prov.pasteSig.Peek()
					a.prov.loading = true
					a.bump()
					go func() {
						v, err := pc.CompleteProviderLogin(context.Background(), id, pasted)
						a.dispatch(func() {
							a.prov.loading = false
							if err != nil {
								v.Status, v.Message = "error", err.Error()
							}
							a.prov.login = &v
							if v.Status == "done" {
								a.prov.mode = ""
								a.prov.login = nil
								a.prov.loginPaste = ""
								setSig(a.prov.pasteSig, "")
							}
							a.refreshProvidersNow()
						})
					}()
				})
			}
			return
		}

		ui.Column().Style(style.Gap(6)).Children(func() {
			display.Text(a.tr("subFormDesc")).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				browserBtn := action.Button(a.tr("browserDeviceLogin"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(a.prov.loading)
				browserBtn.OnClick(func() { a.startSubscriptionLogin(cat) })
				impLabel := a.tr("importLocalSub")
				imp := action.Button(impLabel, action.ButtonProps{Variant: action.Tertiary, Size: action.SizeLG}).Disabled(a.prov.loading)

				imp.OnClick(func() {
					importedMsg := a.tr("importedSubPrefix") + subCatalogName(a.prov.catalog, cat)
					a.runProviderTask(func(pc client.ProvidersClient) (string, error) {
						_, err := pc.ImportProviderSubscription(context.Background(), cat)
						if err != nil {
							return "", err
						}
						a.prov.mode = ""
						return importedMsg, nil
					})
				})
			})
		})

		layout.Divider().Style(style.Margin(4, 0, 4, 0))
		display.TextMuted(a.tr("orPasteSubToken"))
		field.PasswordInput(a.prov.tokenSig, a.tr("subTokenLabel"), field.InputProps{Placeholder: a.tr("subTokenPh")})
		saveTok := action.Button(a.tr("addSubscription"), action.ButtonProps{Variant: action.Primary, Size: action.SizeLG}).Disabled(func() bool {
			a.rev.Get()
			return strings.TrimSpace(a.prov.tokenSig.Get()) == "" || a.prov.loading
		})
		saveTok.OnClick(func() {
			tok := a.prov.tokenSig.Peek()
			addedSubMsg := a.tr("addedSubPrefix") + subCatalogName(a.prov.catalog, cat)
			a.runProviderTask(func(pc client.ProvidersClient) (string, error) {
				_, err := pc.AddSubscriptionToken(context.Background(), cat, tok)
				if err != nil {
					return "", err
				}
				a.prov.mode = ""
				a.prov.token = ""
				setSig(a.prov.tokenSig, "")
				return addedSubMsg, nil
			})
		})
	})
}

func (a *app) startSubscriptionLogin(cat string) {
	pc := a.providerClient()
	if pc == nil || a.prov.loading {
		return
	}
	a.prov.loading = true
	a.prov.providerError = ""
	a.bump()
	go func() {
		v, err := pc.StartProviderLogin(context.Background(), cat)
		a.dispatch(func() {
			a.prov.loading = false
			if err != nil {
				a.prov.providerError = err.Error()
				a.bump()
				return
			}
			a.prov.login = &v
			a.bump()
			if v.URL != "" {
				u := v.URL
				go func() { _ = mygo.Shell.OpenExternal(u) }()
			}
			if v.Auth == "device" || v.Auth == "oauth-pkce" {
				a.pollProviderLogin(v.ID)
			}
		})
	}()
}

func (a *app) pollProviderLogin(id string) {
	pc := a.providerClient()
	if pc == nil {
		return
	}
	go func() {
		for {
			time.Sleep(2 * time.Second)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			v, err := pc.ProviderLoginStatus(ctx, id)
			cancel()
			a.dispatch(func() {
				if err != nil {
					return
				}
				a.prov.login = &v
				if v.Status == "done" {
					a.prov.mode = ""
					a.prov.login = nil
					a.prov.loginPaste = ""
					setSig(a.prov.pasteSig, "")
					a.refreshProvidersNow()
					return
				}
				a.bump()
			})
			if err != nil || v.Status != "pending" {
				return
			}
		}
	}()
}

func writeClipboardText(text string) error {
	return mygo.Clipboard.Write(transfer.TextData(text))
}
