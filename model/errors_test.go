package model

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHasCode(t *testing.T) {
	err := fmt.Errorf("archive: %w", ErrTariffLocked(errors.New("locked")))
	assert.True(t, HasCode(err, CodeTariffLocked))
	assert.False(t, HasCode(err, CodeBulkLocked))
	assert.False(t, HasCode(errors.New("plain"), CodeTariffLocked))
	assert.False(t, HasCode(nil, CodeTariffLocked))
}
