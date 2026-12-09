package ir

import "testing"

func TestFunctionPreservesSignature(t *testing.T) {
	function := Function{ID: FunctionID(1), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "left", Type: TypeID(3)}, {Name: "right", Type: TypeID(4)}}, Result: TypeID(5), Effect: EffectPure, Origin: testOrigin()}
	if !function.Valid() || len(function.Parameters) != 2 || function.Result != TypeID(5) {
		t.Fatal("function signature must be preserved")
	}
}
func TestStorageConstructorHasRepresentationInput(t *testing.T) {
	function := Function{ID: 1, Declaration: 2, Parameters: []FunctionParameter{{Name: "value", Storage: StorageI8}}, Result: 3, Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()}
	if !function.Valid() || !function.Parameters[0].Valid() {
		t.Fatal("storage input must be distinct from the semantic result type")
	}
	for name, mutate := range map[string]func(*Function){
		"both types":    func(f *Function) { f.Parameters[0].Type = 3 },
		"wrong storage": func(f *Function) { f.Parameters[0].Storage = StorageI32 },
		"default":       func(f *Function) { f.Parameters[0].Default = 1 },
		"no marker":     func(f *Function) { f.Storage = 0 },
		"any marker":    func(f *Function) { f.Any = true },
	} {
		f := function
		f.Parameters = append([]FunctionParameter(nil), function.Parameters...)
		mutate(&f)
		if f.Valid() {
			t.Errorf("%s must be invalid", name)
		}
	}
}

func TestFunctionStorageMetadataRequiresOrdinaryPureConstructorSignature(t *testing.T) {
	base := Function{ID: FunctionID(1), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(3)}}, Result: TypeID(3), Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()}
	if !base.Valid() {
		t.Fatal("ordinary pure constructor metadata should be valid")
	}
	for name, function := range map[string]Function{
		"missing result":  {ID: FunctionID(1), Declaration: DeclID(2), Parameters: base.Parameters, Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()},
		"wrong result":    {ID: FunctionID(1), Declaration: DeclID(2), Parameters: base.Parameters, Result: TypeID(4), Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()},
		"effectful":       {ID: FunctionID(1), Declaration: DeclID(2), Parameters: base.Parameters, Result: TypeID(3), Effect: Effectful, Storage: StorageI8, Origin: testOrigin()},
		"generic":         {ID: FunctionID(1), Declaration: DeclID(2), Parameters: base.Parameters, Result: TypeID(3), Effect: EffectPure, Generic: true, Storage: StorageI8, Origin: testOrigin()},
		"invalid storage": {ID: FunctionID(1), Declaration: DeclID(2), Parameters: base.Parameters, Result: TypeID(3), Effect: EffectPure, Storage: StorageKind(0xff), Origin: testOrigin()},
	} {
		if function.Valid() {
			t.Errorf("%s constructor metadata must be invalid", name)
		}
	}
}

func TestFunctionValidity(t *testing.T) {
	for _, effect := range []EffectKind{EffectPure, Effectful} {
		function := Function{
			ID:          FunctionID(1),
			Declaration: DeclID(2),
			Effect:      effect,
			Generic:     effect == EffectPure,
			Origin:      testOrigin(),
		}
		if !function.Valid() {
			t.Errorf("complete function with effect %d must be valid", effect)
		}
	}
}

func TestFunctionRejectsMissingFields(t *testing.T) {
	for name, function := range map[string]Function{
		"missing id":          {Declaration: DeclID(2), Effect: EffectPure, Origin: testOrigin()},
		"missing declaration": {ID: FunctionID(1), Effect: EffectPure, Origin: testOrigin()},
		"missing effect":      {ID: FunctionID(1), Declaration: DeclID(2), Origin: testOrigin()},
		"missing origin":      {ID: FunctionID(1), Declaration: DeclID(2), Effect: EffectPure},
	} {
		if function.Valid() {
			t.Errorf("%s function must be invalid", name)
		}
	}
}
