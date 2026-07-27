package tags

import (
	"reflect"

	"example.com/oci-tenancy-tag-manager/internal/model"
)

func Reconcile(
	currentDefined map[string]map[string]interface{},
	currentFreeform map[string]string,
	set model.TagSet,
	remove model.TagRemove,
) (map[string]map[string]interface{}, map[string]string, bool) {
	defined := cloneDefined(currentDefined)
	freeform := cloneFreeform(currentFreeform)

	for namespace, values := range set.Defined {
		if defined[namespace] == nil {
			defined[namespace] = map[string]interface{}{}
		}
		for key, value := range values {
			defined[namespace][key] = value
		}
	}
	for key, value := range set.Freeform {
		freeform[key] = value
	}

	for _, tag := range remove.Defined {
		if values, found := defined[tag.Namespace]; found {
			delete(values, tag.Key)
			if len(values) == 0 {
				delete(defined, tag.Namespace)
			}
		}
	}
	for _, key := range remove.Freeform {
		delete(freeform, key)
	}

	changed := !reflect.DeepEqual(normalizeDefined(currentDefined), normalizeDefined(defined)) ||
		!reflect.DeepEqual(normalizeFreeform(currentFreeform), normalizeFreeform(freeform))
	return defined, freeform, changed
}

func cloneDefined(source map[string]map[string]interface{}) map[string]map[string]interface{} {
	result := make(map[string]map[string]interface{}, len(source))
	for namespace, values := range source {
		copyValues := make(map[string]interface{}, len(values))
		for key, value := range values {
			copyValues[key] = value
		}
		result[namespace] = copyValues
	}
	return result
}

func cloneFreeform(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func normalizeDefined(value map[string]map[string]interface{}) map[string]map[string]interface{} {
	if len(value) == 0 {
		return map[string]map[string]interface{}{}
	}
	return value
}

func normalizeFreeform(value map[string]string) map[string]string {
	if len(value) == 0 {
		return map[string]string{}
	}
	return value
}
