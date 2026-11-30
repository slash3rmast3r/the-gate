package authz

import (
	"sync"
	"time"

	"github.com/overthecloud/the-gate/internal/models"
	"gorm.io/gorm"
)

type attempt struct {
	fails       int
	lockedUntil time.Time
}

// BruteForce guards login endpoints in-memory with optional Postgres persistence.
type BruteForce struct {
	mu       sync.Mutex
	byKey    map[string]*attempt
	db       *gorm.DB
	maxFails int
	window   time.Duration
	lockFor  time.Duration
}

func NewBruteForce(db *gorm.DB, maxFails int, window, lockFor time.Duration) *BruteForce {
	if maxFails < 1 {
		maxFails = 5
	}
	return &BruteForce{
		byKey:    make(map[string]*attempt),
		db:       db,
		maxFails: maxFails,
		window:   window,
		lockFor:  lockFor,
	}
}

func (b *BruteForce) Allowed(key string) (bool, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.byKey[key]
	if a == nil {
		a = b.loadLocked(key)
		if a != nil {
			b.byKey[key] = a
		}
	}
	if a == nil {
		return true, 0
	}
	if time.Now().Before(a.lockedUntil) {
		return false, time.Until(a.lockedUntil)
	}
	return true, 0
}

func (b *BruteForce) Fail(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.byKey[key]
	if a == nil {
		a = &attempt{}
		b.byKey[key] = a
	}
	a.fails++
	if a.fails >= b.maxFails {
		a.lockedUntil = time.Now().Add(b.lockFor)
		a.fails = 0
	}
	b.persistLocked(key, a)
}

func (b *BruteForce) Success(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.byKey, key)
	b.deletePersisted(key)
}

func (b *BruteForce) loadLocked(key string) *attempt {
	if b.db == nil {
		return nil
	}
	var row models.LoginLockout
	if err := b.db.Where("lock_key = ?", key).First(&row).Error; err != nil {
		return nil
	}
	return &attempt{fails: row.Fails, lockedUntil: row.LockedUntil}
}

func (b *BruteForce) persistLocked(key string, a *attempt) {
	if b.db == nil {
		return
	}
	row := models.LoginLockout{
		LockKey:     key,
		Fails:       a.fails,
		LockedUntil: a.lockedUntil,
		UpdatedAt:   time.Now(),
	}
	_ = b.db.Where("lock_key = ?", key).Assign(row).FirstOrCreate(&row).Error
}

func (b *BruteForce) deletePersisted(key string) {
	if b.db == nil {
		return
	}
	_ = b.db.Where("lock_key = ?", key).Delete(&models.LoginLockout{}).Error
}