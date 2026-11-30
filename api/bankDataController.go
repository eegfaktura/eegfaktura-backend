package api

import (
	"errors"
	"net/http"
	"strings"

	"at.ourproject/vfeeg-backend/api/middleware"
	"at.ourproject/vfeeg-backend/model"
)

// "Bankdaten übernehmen" (konzept-bankdaten-plattform-gemeinschaft.md): the bank data of every community into its
// member of the platform community. Superuser-only routes of the bulk change router (InitBulkChangeRouter), so the
// admin host reaches them under /api/bulkchange/… like the bulk change. The platform community comes from the
// header tenant. IBAN, owner and bank name are never logged and never answered in clear text.

// bankDataPreview takes no body: the plan depends on the community only.
func (h *BulkChangeHandler) bankDataPreview() middleware.JWTHandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, _ *middleware.PlatformClaims, tenant string) {
		eeg, err := h.db.BulkEeg(r.Context(), tenant)
		if err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		plan, err := h.db.BankDataPreview(r.Context(), eeg)
		if err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		respondWithJSON(w, http.StatusOK, plan)
	}
}

func (h *BulkChangeHandler) bankDataApply() middleware.JWTHandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, claims *middleware.PlatformClaims, tenant string) {
		// the token's user goes into lastModifiedBy, as in the bulk change
		if strings.TrimSpace(claims.Username) == "" {
			respondBulkError(w, r, tenant, model.ErrBulkNoUser(errors.New("Im Anmelde-Token fehlt der Benutzername; "+
				"die Bankdaten werden nicht übernommen.")))
			return
		}
		eeg, err := h.db.BulkEeg(r.Context(), tenant)
		if err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		var req model.BankApplyRequest
		if err := decodeBulk(w, r, &req); err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		if err := req.ValidateItems(); err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		res, err := h.db.BankDataApply(r.Context(), eeg, claims.Username, &req)
		if err != nil {
			respondBulkError(w, r, tenant, err)
			return
		}
		respondWithJSON(w, http.StatusOK, res)
	}
}
