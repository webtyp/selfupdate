package updates

import (
	"webtyp.com/crud"
	"webtyp.com/model"
)

// Read fetches the supervisor's current status as a single-row list.
func (p *SoftwareUpdate) Read(a crud.CurrentUser, filter *SoftwareUpdate, args crud.ReadArgs, m *Module) (model.ModelSlice, error) {
	st, err := m.service.UpdateStatus()
	if err != nil {
		return nil, mapServiceErr(err)
	}
	return &SoftwareUpdateList{
		{
			Version:   st.RunningVersion,
			Available: st.WaitingVersion,
			Phase:     st.Phase,
			Message:   st.Message,
		},
	}, nil
}
