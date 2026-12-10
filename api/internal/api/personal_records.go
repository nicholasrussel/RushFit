package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// GET /v1/personal-records
func (s *Server) listPersonalRecords(c *gin.Context) {
	uid := currentUser(c).ID
	ctx := c.Request.Context()

	// Lazy backfill: jika belum ada record sama sekali, hitung dari seluruh riwayat.
	has, err := s.db.HasPersonalRecords(ctx, uid)
	if err != nil {
		fail(c, err)
		return
	}
	if !has {
		// Best-effort: skip jika gagal (data masih bisa kosong)
		_ = s.db.BackfillPersonalRecords(ctx, uid)
	}

	records, err := s.db.ListPersonalRecords(ctx, uid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, records)
}
