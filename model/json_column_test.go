package model

import (
	"database/sql/driver"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestJSONColumnValuersReturnString(t *testing.T) {
	testCases := map[string]driver.Valuer{
		"channel_info": ChannelInfo{IsMultiKey: true, MultiKeySize: 2},
		"properties":   Properties{Input: "hello"},
		"private_data": TaskPrivateData{Key: "key"},
		"json_value":   JSONValue(`[{"key":"value"}]`),
	}

	for name, valuer := range testCases {
		t.Run(name, func(t *testing.T) {
			value, err := valuer.Value()
			require.NoError(t, err)
			_, ok := value.(string)
			assert.True(t, ok, "JSON column Valuer returned %T", value)
		})
	}
}

func TestJSONColumnScannersAcceptStringAndBytes(t *testing.T) {
	for _, useBytes := range []bool{true, false} {
		channelInfoValue := interface{}(`{"is_multi_key":true,"multi_key_size":2}`)
		propertiesValue := interface{}(`{"input":"hello"}`)
		privateDataValue := interface{}(`{"key":"key"}`)
		if useBytes {
			channelInfoValue = []byte(channelInfoValue.(string))
			propertiesValue = []byte(propertiesValue.(string))
			privateDataValue = []byte(privateDataValue.(string))
		}

		t.Run(map[bool]string{true: "bytes", false: "string"}[useBytes], func(t *testing.T) {
			var info ChannelInfo
			require.NoError(t, info.Scan(channelInfoValue))
			assert.True(t, info.IsMultiKey)
			assert.Equal(t, 2, info.MultiKeySize)

			var properties Properties
			require.NoError(t, properties.Scan(propertiesValue))
			assert.Equal(t, "hello", properties.Input)

			var privateData TaskPrivateData
			require.NoError(t, privateData.Scan(privateDataValue))
			assert.Equal(t, "key", privateData.Key)
		})
	}
}

func TestJSONColumnDatabaseRoundTrip(t *testing.T) {
	type row struct {
		ID          int `gorm:"primaryKey"`
		Name        string
		Info        ChannelInfo     `gorm:"type:json"`
		Properties  Properties      `gorm:"type:json"`
		PrivateData TaskPrivateData `gorm:"type:json"`
		Payload     JSONValue       `gorm:"type:json"`
		Other       string          `gorm:"type:text"`
	}
	const payload = `{"id":9007199254740993,"count":0,"enabled":false}`
	const logData = `{"content":"\u003ctag\u003e图片","id":9007199254740993}`
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "json.db"))
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			const tableName = "json_codec_round_trip"
			table := db.Model(&row{}).Table(tableName).Session(&gorm.Session{})
			require.NoError(t, table.AutoMigrate(&row{}))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(tableName)) })
			var version string
			if dialect == "sqlite" {
				require.NoError(t, db.Raw("select sqlite_version()").Scan(&version).Error)
			} else {
				require.NoError(t, db.Raw("select version()").Scan(&version).Error)
			}
			t.Logf("%s version: %s", dialect, version)
			require.NoError(t, table.Create(map[string]any{
				"name":         "legacy",
				"info":         `{"is_multi_key":true,"multi_key_size":2,"multi_key_status_list":{"0":1,"1":0},"multi_key_polling_index":0,"multi_key_mode":""}`,
				"properties":   `{"input":"\u003cp\u003e图片\u003c/p\u003e"}`,
				"private_data": `{"upstream_task_id":"upstream-1","plugin_state":` + payload + `}`,
				"payload":      payload,
				"other":        logData,
			}).Error)
			require.NoError(t, table.AutoMigrate(&row{}))
			other, err := common.Marshal(map[string]any{"content": "<tag>图片", "id": json.Number("9007199254740993")})
			require.NoError(t, err)
			current := row{
				Name:        "current",
				Info:        ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyStatusList: map[int]int{0: 1, 1: 0}},
				Properties:  Properties{Input: "<p>图片</p>"},
				PrivateData: TaskPrivateData{UpstreamTaskID: "upstream-1", PluginState: json.RawMessage(payload)},
				Payload:     JSONValue(payload),
				Other:       string(other),
			}
			require.NoError(t, table.Create(&current).Error)
			for _, name := range []string{"legacy", "current"} {
				t.Run(name, func(t *testing.T) {
					var got row
					require.NoError(t, table.Where("name = ?", name).First(&got).Error)
					assert.Equal(t, current.Info, got.Info)
					assert.Equal(t, current.Properties, got.Properties)
					assert.Equal(t, "upstream-1", got.PrivateData.UpstreamTaskID)
					assert.JSONEq(t, payload, string(got.PrivateData.PluginState))
					assert.Equal(t, logData, got.Other)
					var decoded struct {
						ID      json.Number `json:"id"`
						Count   *int        `json:"count"`
						Enabled *bool       `json:"enabled"`
					}
					require.NoError(t, common.Unmarshal(got.Payload, &decoded))
					assert.Equal(t, json.Number("9007199254740993"), decoded.ID)
					require.NotNil(t, decoded.Count)
					require.NotNil(t, decoded.Enabled)
					assert.Zero(t, *decoded.Count)
					assert.False(t, *decoded.Enabled)
				})
			}
			require.NoError(t, table.Create(&row{Name: "empty"}).Error)
			var empty row
			require.NoError(t, table.Where(map[string]any{
				"name": "empty", "properties": nil, "private_data": nil, "payload": nil,
			}).First(&empty).Error)
			assert.Equal(t, Properties{}, empty.Properties)
			assert.Equal(t, TaskPrivateData{}, empty.PrivateData)
			assert.Nil(t, empty.Payload)
		})
	}
}
