package tpl

import (
	"fmt"

	"github.com/emirpasic/gods/maps/treemap"
)

type TplManager struct {
	itemTplById      *treemap.Map
	matchModeTplById *treemap.Map
	shopTplById      *treemap.Map
}

func Load() (*TplManager, error) {
	m := &TplManager{}
	var err error
	if m.itemTplById, err = loadTable("item.txt", parseItem, func(t *ItemTpl) int { return t.Id }, "id", "category", "name"); err != nil {
		return nil, err
	}
	if m.matchModeTplById, err = loadTable("matchmode.txt", parseMatchMode, func(t *MatchModeTpl) int { return t.Id }, "id", "name", "playerCount", "mapIds", "matchTimeoutSec"); err != nil {
		return nil, err
	}
	if m.shopTplById, err = loadTable("shop.txt", parseShop, func(t *ShopTpl) int { return t.Id }, "id", "type", "cost", "reward", "refresh", "buyLimit"); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *TplManager) GetShopTpl(id int) (*ShopTpl, bool) {
	return getTpl[ShopTpl](m.shopTplById, id)
}

func (m *TplManager) GetItemTpl(id int) (*ItemTpl, bool) {
	return getTpl[ItemTpl](m.itemTplById, id)
}

func (m *TplManager) GetMatchModeTpl(id int) (*MatchModeTpl, bool) {
	return getTpl[MatchModeTpl](m.matchModeTplById, id)
}

func loadTable[T any](fileName string, parse func([]string) (*T, error), idOf func(*T) int, headers ...string) (*treemap.Map, error) {
	rows, err := readRows(fileName, headers...)
	if err != nil {
		return nil, fmt.Errorf("tpl %s read: %w", fileName, err)
	}
	tplById := treemap.NewWithIntComparator()
	for i, row := range rows {
		t, err := parse(row)
		if err != nil {
			return nil, fmt.Errorf("tpl %s row %d: %w", fileName, i+2, err)
		}
		id := idOf(t)
		if _, dup := tplById.Get(id); dup {
			return nil, fmt.Errorf("tpl %s duplicate id %d", fileName, id)
		}
		tplById.Put(id, t)
	}
	return tplById, nil
}

func getTpl[T any](tplById *treemap.Map, id int) (*T, bool) {
	v, ok := tplById.Get(id)
	if !ok {
		return nil, false
	}
	return v.(*T), true
}
