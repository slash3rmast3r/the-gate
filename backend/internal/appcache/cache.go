// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package appcache

import (
	"sync"

	"github.com/overthecloud/the-gate/internal/models"
	"github.com/overthecloud/the-gate/internal/store"
	"gorm.io/gorm"
)

// Cache holds a snapshot of control-plane data used by edge forwardAuth handlers.
type Cache struct {
	mu     sync.RWMutex
	apps   []models.Application
	rules  []models.SecurityRule
	groups map[string]models.IPGroup
}

func New() *Cache {
	return &Cache{groups: map[string]models.IPGroup{}}
}

// Refresh reloads applications, security rules, and IP groups from the database.
func (c *Cache) Refresh(db *gorm.DB) error {
	apps, err := store.ListApplications(db)
	if err != nil {
		return err
	}
	rules, err := store.ListSecurityRules(db)
	if err != nil {
		return err
	}
	groupsList, err := store.ListIPGroups(db)
	if err != nil {
		return err
	}
	groups := make(map[string]models.IPGroup, len(groupsList))
	for _, g := range groupsList {
		groups[g.ID.String()] = g
	}
	c.mu.Lock()
	c.apps = apps
	c.rules = rules
	c.groups = groups
	c.mu.Unlock()
	return nil
}

func (c *Cache) Invalidate() {
	c.mu.Lock()
	c.apps = nil
	c.rules = nil
	c.groups = map[string]models.IPGroup{}
	c.mu.Unlock()
}

func (c *Cache) Snapshot() (apps []models.Application, rules []models.SecurityRule, groups map[string]models.IPGroup) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	apps = append([]models.Application(nil), c.apps...)
	rules = append([]models.SecurityRule(nil), c.rules...)
	groups = make(map[string]models.IPGroup, len(c.groups))
	for k, v := range c.groups {
		groups[k] = v
	}
	return apps, rules, groups
}