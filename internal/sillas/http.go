package sillas

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func (s *Service) Routes(mux *http.ServeMux) {
	s.registerScreens(mux)
	mux.HandleFunc("GET /catalog", s.catalog)
	mux.HandleFunc("POST /charges", s.sale.AsCustomer(s.log, s.proposeCustomer))
	mux.HandleFunc("POST /team/charges", s.sale.AsTeam(s.log, s.proposeTeam))
	mux.HandleFunc("GET /settings/staff", s.sale.AsMerchant(s.log, s.readStaff))
	mux.HandleFunc("POST /settings/staff", s.sale.AsMerchant(s.log, s.addStaff))
	mux.HandleFunc("PUT /settings/staff/{id}", s.sale.AsMerchant(s.log, s.updateStaff))
	mux.HandleFunc("DELETE /settings/staff/{id}", s.sale.AsMerchant(s.log, s.deactivateStaff))
	mux.HandleFunc("GET /settings/services", s.sale.AsMerchant(s.log, s.readServices))
	mux.HandleFunc("POST /settings/services", s.sale.AsMerchant(s.log, s.addService))
	mux.HandleFunc("PUT /settings/services/{id}", s.sale.AsMerchant(s.log, s.updateService))
	mux.HandleFunc("DELETE /settings/services/{id}", s.sale.AsMerchant(s.log, s.deactivateService))
	mux.HandleFunc("GET /settings/tips", s.sale.AsMerchant(s.log, s.readTips))
	mux.HandleFunc("PUT /settings/tips", s.sale.AsMerchant(s.log, s.updateTips))
	mux.HandleFunc("GET /settings/week", s.sale.AsMerchant(s.log, s.readWeek))
	mux.HandleFunc("POST /settings/cash", s.sale.AsMerchant(s.log, s.createCash))
	mux.HandleFunc("DELETE /settings/cash/{id}", s.sale.AsMerchant(s.log, s.deleteCash))
	mux.HandleFunc("PUT /settings/payouts/{staff_id}", s.sale.AsMerchant(s.log, s.markPayout))
	mux.HandleFunc("DELETE /settings/payouts/{staff_id}", s.sale.AsMerchant(s.log, s.unmarkPayout))
	mux.HandleFunc("PUT /settings/charges/{id}/staff", s.sale.AsMerchant(s.log, s.reassignCharge))
}

func (s *Service) readWeek(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	start, err := s.weekFromQuery(r, "start", true)
	if err != nil {
		s.replyWeekError(w, err, "No encontramos el corte.")
		return
	}
	report, err := s.loadWeek(r.Context(), merchant.InstallID, start)
	if err != nil {
		s.replyWeekError(w, err, "No encontramos el corte.")
		return
	}
	sale.Reply(w, http.StatusOK, report)
}

func (s *Service) createCash(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var in struct {
		StaffID   uuid.UUID   `json:"staff_id"`
		ServiceID uuid.UUID   `json:"service_id"`
		ExtraIDs  []uuid.UUID `json:"extra_ids"`
		TipCents  *int64      `json:"tip_cents"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	tipCents := int64(0)
	if in.TipCents != nil {
		tipCents = *in.TipCents
	}
	id, err := s.RecordCash(r.Context(), merchant.InstallID, CashCharge{
		StaffID:   in.StaffID,
		ServiceID: in.ServiceID,
		ExtraIDs:  in.ExtraIDs,
		TipCents:  tipCents,
	})
	switch {
	case errors.Is(err, ErrInvalidCharge):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el servicio y sus extras.")
	case errors.Is(err, ErrInvalidTip):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa la propina.")
	case errors.Is(err, ErrCatalogChanged):
		sale.ReplyError(w, http.StatusConflict, "El catálogo cambió. Vuelve a elegir.")
	case errors.Is(err, ErrPayoutConflict):
		sale.ReplyError(w, http.StatusConflict, "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.")
	case err != nil:
		s.fail(w, err)
	default:
		sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
	}
}

func (s *Service) deleteCash(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos ese cobro.")
		return
	}
	if err := s.deleteCashCharge(r.Context(), merchant.InstallID, id); err != nil {
		s.replyWeekError(w, err, "No encontramos ese cobro.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) markPayout(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	staffID, err := uuid.Parse(r.PathValue("staff_id"))
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa a la persona.")
		return
	}
	var in struct {
		AmountCents *int64 `json:"amount_cents"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if in.AmountCents == nil {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el corte.")
		return
	}
	week, err := s.weekFromQuery(r, "week", false)
	if err != nil {
		s.replyWeekError(w, err, "No encontramos a esa persona.")
		return
	}
	if err := s.savePayout(r.Context(), merchant.InstallID, staffID, week, *in.AmountCents); err != nil {
		s.replyWeekError(w, err, "No encontramos a esa persona.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) unmarkPayout(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	staffID, err := uuid.Parse(r.PathValue("staff_id"))
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa a la persona.")
		return
	}
	week, err := s.weekFromQuery(r, "week", false)
	if err != nil {
		s.replyWeekError(w, err, "No encontramos a esa persona.")
		return
	}
	if err := s.deletePayout(r.Context(), merchant.InstallID, staffID, week); err != nil {
		s.replyWeekError(w, err, "No encontramos a esa persona.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) reassignCharge(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	chargeID, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos ese cobro.")
		return
	}
	var in struct {
		StaffID uuid.UUID `json:"staff_id"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if in.StaffID == uuid.Nil {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa a la persona.")
		return
	}
	if err := s.reassignPaidCharge(r.Context(), merchant.InstallID, chargeID, in.StaffID); err != nil {
		s.replyWeekError(w, err, "No encontramos ese cobro o esa persona.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) weekFromQuery(r *http.Request, key string, defaultCurrent bool) (time.Time, error) {
	if !r.URL.Query().Has(key) {
		if !defaultCurrent {
			return time.Time{}, ErrInvalidWeek
		}
		return s.currentWeekStart(r.Context())
	}
	return parseWeekStart(r.URL.Query().Get(key))
}

func (s *Service) replyWeekError(w http.ResponseWriter, err error, notFound string) {
	switch {
	case errors.Is(err, ErrInvalidWeek):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa la semana.")
	case errors.Is(err, ErrInvalidStaff):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa a la persona.")
	case errors.Is(err, ErrPayoutConflict):
		sale.ReplyError(w, http.StatusConflict, "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.")
	case errors.Is(err, ErrPayoutChanged):
		sale.ReplyError(w, http.StatusConflict, "El corte cambió. Revísalo y vuelve a marcar.")
	case errors.Is(err, ErrNotFound):
		sale.ReplyError(w, http.StatusNotFound, notFound)
	default:
		s.log.Error("weekly cut operation failed", "error", err)
		sale.ReplyError(w, http.StatusInternalServerError, "Algo falló. Intenta otra vez.")
	}
}

func (s *Service) readTips(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	amounts, err := readTipAmounts(r.Context(), s.db, merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string][]int64{"amounts_cents": amounts})
}

func (s *Service) updateTips(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var in struct {
		AmountsCents *[]int64 `json:"amounts_cents"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if in.AmountsCents == nil {
		s.fail(w, ErrInvalidTipConfig)
		return
	}
	if err := s.saveTipAmounts(r.Context(), merchant.InstallID, *in.AmountsCents); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) readStaff(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	staff, err := s.listStaff(r.Context(), merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"staff": staff})
}

func (s *Service) addStaff(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var in struct {
		Nickname string `json:"nickname"`
		Percent  *int   `json:"percent"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if in.Percent == nil {
		s.fail(w, ErrInvalidStaff)
		return
	}
	staff, err := s.insertStaff(r.Context(), merchant.InstallID, in.Nickname, *in.Percent)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": staff.ID})
}

func (s *Service) updateStaff(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos a esa persona.")
		return
	}
	var in struct {
		Nickname string `json:"nickname"`
		Percent  *int   `json:"percent"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if in.Percent == nil {
		s.fail(w, ErrInvalidStaff)
		return
	}
	if err := s.editStaffCatalog(r.Context(), merchant.InstallID, id, in.Nickname, *in.Percent); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) deactivateStaff(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos a esa persona.")
		return
	}
	if err := s.softDeleteStaff(r.Context(), merchant.InstallID, id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) readServices(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	services, err := s.listServices(r.Context(), merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"services": services})
}

func (s *Service) addService(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var in ServiceItem
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	item, err := s.insertService(r.Context(), merchant.InstallID, in)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, map[string]uuid.UUID{"id": item.ID})
}

func (s *Service) updateService(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos ese servicio.")
		return
	}
	var in ServiceItem
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if err := s.editServiceCatalog(r.Context(), merchant.InstallID, id, in); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) deactivateService(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, err := pathID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos ese servicio.")
		return
	}
	if err := s.softDeleteService(r.Context(), merchant.InstallID, id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) catalog(w http.ResponseWriter, r *http.Request) {
	install, err := sale.InstallID(r)
	if err != nil {
		sale.ReplyError(w, http.StatusBadRequest, "No encontramos este comercio.")
		return
	}
	staff, services, extras, err := s.publicCatalog(r.Context(), install)
	if err != nil {
		s.fail(w, err)
		return
	}
	tips, err := readTipAmounts(r.Context(), s.db, install)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{
		"staff": staff, "services": services, "extras": extras, "tips_cents": tips,
	})
}

func (s *Service) proposeCustomer(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	var in struct {
		InstallID uuid.UUID   `json:"install_id"`
		StaffID   uuid.UUID   `json:"staff_id"`
		ServiceID uuid.UUID   `json:"service_id"`
		TipCents  *int64      `json:"tip_cents"`
		ExtraIDs  []uuid.UUID `json:"extra_ids"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if len(in.ExtraIDs) > 0 {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el servicio y sus extras.")
		return
	}
	if in.TipCents == nil {
		s.fail(w, ErrInvalidTip)
		return
	}
	proposalID, err := s.ProposeCustomer(r.Context(), sale.Pass(r), CustomerCharge{
		InstallID: customer.InstallID,
		StaffID:   in.StaffID,
		ServiceID: in.ServiceID,
		TipCents:  *in.TipCents,
	})
	if errors.Is(err, ErrInvalidCharge) {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el servicio.")
		return
	}
	if errors.Is(err, ErrInvalidTip) {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa la propina.")
		return
	}
	if errors.Is(err, ErrCatalogChanged) {
		sale.ReplyError(w, http.StatusConflict, "El catálogo cambió. Vuelve a elegir.")
		return
	}
	sale.ReplyProposal(w, s.log, proposalID, err)
}

func (s *Service) proposeTeam(w http.ResponseWriter, r *http.Request, team sale.Team) {
	var charge TeamCharge
	if !sale.ReadJSON(w, r, &charge) {
		return
	}
	// The install comes from the verified pass, never from the request body.
	charge.InstallID = team.InstallID
	proposalID, err := s.ProposeTeam(r.Context(), sale.Pass(r), charge)
	if errors.Is(err, ErrInvalidCharge) {
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el servicio y sus extras.")
		return
	}
	if errors.Is(err, ErrCatalogChanged) {
		sale.ReplyError(w, http.StatusConflict, "El catálogo cambió. Vuelve a elegir.")
		return
	}
	sale.ReplyProposal(w, s.log, proposalID, err)
}

func pathID(r *http.Request) (uuid.UUID, error) {
	return uuid.Parse(r.PathValue("id"))
}

func (s *Service) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidStaff):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el apodo y el porcentaje.")
	case errors.Is(err, ErrInvalidService):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el nombre y el precio.")
	case errors.Is(err, ErrInvalidTip):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa la propina.")
	case errors.Is(err, ErrInvalidTipConfig):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa los montos de propina.")
	case errors.Is(err, ErrLimitReached):
		sale.ReplyError(w, http.StatusBadRequest, "Llegaste al límite de opciones activas.")
	case errors.Is(err, ErrDuplicateStaff):
		sale.ReplyError(w, http.StatusConflict, "Ya tienes a alguien con ese apodo.")
	case errors.Is(err, ErrDuplicateService):
		sale.ReplyError(w, http.StatusConflict, "Ya tienes una opción con ese nombre.")
	case errors.Is(err, ErrNotFound):
		sale.ReplyError(w, http.StatusNotFound, "No encontramos esa opción.")
	default:
		s.log.Error("catalog operation failed", "error", err)
		sale.ReplyError(w, http.StatusInternalServerError, "Algo falló. Intenta otra vez.")
	}
}
