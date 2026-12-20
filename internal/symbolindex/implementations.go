package symbolindex

// Implementations finds classes and structs with the requested base name,
// following parent types and subinterfaces by simple name.
func Implementations(records []Record, typeName string) ([]Record, []string) {
	if typeName == "" {
		return nil, nil
	}
	children := make(map[string][]int)
	for i, r := range records {
		if r.Kind != KindClass && r.Kind != KindStruct && r.Kind != KindInterface {
			continue
		}
		for _, base := range r.Bases {
			children[base] = append(children[base], i)
		}
	}
	wanted := make(map[int]bool)
	seen := map[string]bool{typeName: true}
	queue := []string{typeName}
	for head := 0; head < len(queue); head++ {
		for _, i := range children[queue[head]] {
			rec := records[i]
			if rec.Kind == KindClass || rec.Kind == KindStruct {
				wanted[i] = true
			}
			if !seen[rec.Name] {
				seen[rec.Name] = true
				queue = append(queue, rec.Name)
			}
		}
	}
	var result []Record
	for i, r := range records {
		if wanted[i] {
			result = append(result, r)
		}
	}
	return result, queue
}
