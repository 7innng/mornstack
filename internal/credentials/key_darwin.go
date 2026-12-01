// Package credentials stores custom-provider keys under their exact endpoint.
package credentials

import (
	"github.com/7innng/mornstack/internal/model"
	"github.com/keybase/go-keychain"
)

const serviceName = "Mornstack API"

func Load(endpoint string) (string, error) {
	data, err := keychain.GetGenericPassword(serviceName, endpoint, serviceName, "")
	if err != nil || len(data) == 0 {
		return "", model.NewError(model.InvalidInput, "无法读取钥匙串中的 API Key，请重新填写。")
	}
	return string(data), nil
}

func Save(endpoint, key string) error {
	item := keychain.NewGenericPassword(serviceName, endpoint, serviceName, []byte(key), "")
	item.SetAccessible(keychain.AccessibleWhenUnlockedThisDeviceOnly)
	err := keychain.AddItem(item)
	if err == keychain.ErrorDuplicateItem {
		query := keychain.NewItem()
		query.SetSecClass(keychain.SecClassGenericPassword)
		query.SetService(serviceName)
		query.SetAccount(endpoint)
		change := keychain.NewItem()
		change.SetData([]byte(key))
		err = keychain.UpdateItem(query, change)
	}
	if err != nil {
		return model.NewError(model.InvalidInput, "无法保存 API Key 到 macOS 钥匙串。")
	}
	return nil
}

func Remove(endpoint string) error {
	err := keychain.DeleteGenericPasswordItem(serviceName, endpoint)
	if err != nil && err != keychain.ErrorItemNotFound {
		return model.NewError(model.InvalidInput, "无法从钥匙串移除 API Key。")
	}
	return nil
}
