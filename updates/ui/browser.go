package ui

import (
	"webtyp.com/crud"
	. "webtyp.com/dom"
	h "webtyp.com/html"
	"webtyp.com/lang"
	"webtyp.com/model"
	"webtyp.com/msgtype"
	"webtyp.com/router"
	"webtyp.com/selfupdate/updates"
	"webtyp.com/view"
	"webtyp.com/widget"
)

// ID and Label identify the Updates screen in the app menu.
const (
	ID                    = "software_update"
	Label       lang.Text = "Updates"
	descUpdates lang.Text = "Check for software updates and apply a waiting release."
)

const (
	textCurrentVersion   lang.Text = "Current version"
	textAvailableVersion lang.Text = "Available version"
	textPhase            lang.Text = "Status"
	textCheckNow         lang.Text = "Check now"
	textApplyUpdate      lang.Text = "Apply update"
	textNoVersion        lang.Text = "None"
	textPhaseIdle        lang.Text = "Up to date"
	textPhaseChecking    lang.Text = "Checking for updates"
	textPhaseAvailable   lang.Text = "Update available"
	textPhaseApplying    lang.Text = "Applying update"
	textPhaseRolledBack  lang.Text = "Rolled back to previous version"
	textPhaseBackingUp   lang.Text = "Backing up database"
	textPhaseRestoring   lang.Text = "Restoring database"
)

const nameUpdatesView = widget.Name("updatesview")

// Screens declares the "Updates" screen for the app menu.
func Screens(d view.BrowserDeps) []view.Screen {
	return []view.Screen{
		{
			ID:          ID,
			Label:       Label,
			Help:        descUpdates,
			Icon:        ID,
			Permission:  model.ResourceOf(&updates.SoftwareUpdateModel),
			PrimaryCard: newUpdatesView(d.Caller),
		},
	}
}

type updatesView struct {
	Element
	caller   router.Caller
	notifier view.Notifier

	version   *SignalString
	available *SignalString
	phase     *SignalString
	canApply  *SignalBool
	busy      *SignalBool
}

func newUpdatesView(caller router.Caller) *updatesView {
	return &updatesView{
		caller:    caller,
		version:   NewString(""),
		available: NewString(lang.Translate(textNoVersion).String()),
		phase:     NewString(lang.Translate(textPhaseIdle).String()),
		canApply:  NewBool(false),
		busy:      NewBool(false),
	}
}

func (v *updatesView) WidgetName() widget.Name     { return nameUpdatesView }
func (v *updatesView) WidgetKind() widget.Kind     { return widget.Region }
func (v *updatesView) UseNotifier(n view.Notifier) { v.notifier = n }

func (v *updatesView) Activate() {
	v.loadStatus()
}

func (v *updatesView) Render() *Element {
	applyBtn := h.Button().
		Attr("type", "button").
		Attr("name", "updates-apply").
		Text(lang.Translate(textApplyUpdate).String()).
		BindAttrBoolFunc("disabled", func() bool { return v.busy.Get() }).
		OnClick(func(Event) { v.applyUpdate() })

	return h.Div().Child(
		h.Div().Child(
			h.P().Child(h.Strong().Text(lang.Translate(textCurrentVersion).String()+": "), h.Span().BindText(v.version)),
			h.P().Child(h.Strong().Text(lang.Translate(textAvailableVersion).String()+": "), h.Span().BindText(v.available)),
			h.P().Child(h.Strong().Text(lang.Translate(textPhase).String()+": "), h.Span().BindText(v.phase)),
		),
		h.Div().Child(
			h.Button().
				Attr("type", "button").
				Attr("name", "updates-check").
				Text(lang.Translate(textCheckNow).String()).
				BindAttrBoolFunc("disabled", func() bool { return v.busy.Get() }).
				OnClick(func(Event) { v.checkNow() }),
			Show(v.canApply, func() *Element { return applyBtn }),
		),
	)
}

func (v *updatesView) loadStatus() {
	if v.caller == nil {
		return
	}
	var list updates.SoftwareUpdateList
	v.caller.Call(
		router.Operation{Module: updates.ModelName, Entity: (&updates.SoftwareUpdate{}).ModelName(), Action: model.Read},
		&crud.ReadArgs{},
		&list,
		func(err error) {
			if err != nil {
				v.notifyErr(err)
				return
			}
			if len(list) == 0 {
				return
			}
			st := list[0]
			v.version.Set(st.Version)
			if st.Available != "" {
				v.available.Set(st.Available)
			} else {
				v.available.Set(lang.Translate(textNoVersion).String())
			}
			v.phase.Set(phaseText(st.Phase))
			v.canApply.Set(st.Phase == "available")
			if st.Message != "" {
				v.notifyErr(errText(st.Message))
			}
		},
	)
}

func (v *updatesView) checkNow() {
	if v.caller == nil || v.busy.Get() {
		return
	}
	v.busy.Set(true)
	v.caller.Call(
		router.Operation{Module: updates.ModelName, Entity: (&updates.SoftwareUpdateCheck{}).ModelName(), Action: model.Create},
		&crud.CreateArgs{Records: []model.Model{&updates.SoftwareUpdateCheck{}}},
		nil,
		func(err error) {
			v.busy.Set(false)
			if err != nil {
				v.notifyErr(err)
				return
			}
			v.loadStatus()
		},
	)
}

func (v *updatesView) applyUpdate() {
	if v.caller == nil || v.busy.Get() {
		return
	}
	v.busy.Set(true)
	v.caller.Call(
		router.Operation{Module: updates.ModelName, Entity: (&updates.SoftwareUpdateApply{}).ModelName(), Action: model.Create},
		&crud.CreateArgs{Records: []model.Model{&updates.SoftwareUpdateApply{}}},
		nil,
		func(err error) {
			v.busy.Set(false)
			if err != nil {
				v.notifyErr(err)
				return
			}
			v.loadStatus()
		},
	)
}

func (v *updatesView) notifyErr(err error) {
	if v.notifier != nil && err != nil {
		v.notifier.Notify(msgtype.Error, err.Error(), view.Persistent())
	}
}

type errText string

func (e errText) Error() string { return string(e) }

func phaseText(phase string) string {
	switch phase {
	case "checking":
		return lang.Translate(textPhaseChecking).String()
	case "available":
		return lang.Translate(textPhaseAvailable).String()
	case "applying":
		return lang.Translate(textPhaseApplying).String()
	case "rolled_back":
		return lang.Translate(textPhaseRolledBack).String()
	case "backing_up":
		return lang.Translate(textPhaseBackingUp).String()
	case "restoring":
		return lang.Translate(textPhaseRestoring).String()
	default:
		return lang.Translate(textPhaseIdle).String()
	}
}
