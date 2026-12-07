package tpl

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	commontpl "gobattle/common/tpl"
	"gobattle/game/domain"
)

func readRows(fileName string, headers ...string) ([][]string, error) {
	file, err := commontpl.Files.Open(fileName)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.Comma = '\t'
	reader.FieldsPerRecord = len(headers)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 || len(records[0]) != len(headers) {
		return nil, fmt.Errorf("invalid header")
	}
	for i, header := range headers {
		if records[0][i] != header {
			return nil, fmt.Errorf("invalid header %q at column %d", records[0][i], i+1)
		}
	}
	return records[1:], nil
}

func parseInt(value string) (int, error) {
	return strconv.Atoi(value)
}

func parseItem(row []string) (*ItemTpl, error) {
	id, err := parseInt(row[0])
	if err != nil {
		return nil, err
	}
	category, err := parseInt(row[1])
	if err != nil {
		return nil, err
	}
	return &ItemTpl{Id: id, Category: domain.ItemCategory(category), Name: row[2]}, nil
}

func parseMatchMode(row []string) (*MatchModeTpl, error) {
	id, err := parseInt(row[0])
	if err != nil {
		return nil, err
	}
	playerCount, err := parseInt(row[2])
	if err != nil {
		return nil, err
	}
	mapParts := strings.Split(row[3], ",")
	mapIds := make([]int, len(mapParts))
	for i, part := range mapParts {
		mapIds[i], err = parseInt(part)
		if err != nil {
			return nil, err
		}
	}
	matchTimeoutSec, err := parseInt(row[4])
	if err != nil {
		return nil, err
	}
	return &MatchModeTpl{Id: id, Name: row[1], PlayerCount: playerCount, MapIds: mapIds, MatchTimeoutSec: matchTimeoutSec}, nil
}

func parseShop(row []string) (*ShopTpl, error) {
	id, err := parseInt(row[0])
	if err != nil {
		return nil, err
	}
	typ, err := parseInt(row[1])
	if err != nil {
		return nil, err
	}
	refresh, err := parseInt(row[4])
	if err != nil {
		return nil, err
	}
	buyLimit, err := parseInt(row[5])
	if err != nil {
		return nil, err
	}
	return &ShopTpl{Id: id, Type: typ, Cost: row[2], Reward: row[3], Refresh: refresh, BuyLimit: buyLimit}, nil
}
