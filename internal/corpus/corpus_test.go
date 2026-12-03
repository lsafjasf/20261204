package corpus

import "testing"

func TestBuildShapeAndLabels(t *testing.T) {
	c := Build()
	if len(c.Topics) != 8 {
		t.Fatalf("topics = %d; want 8", len(c.Topics))
	}
	if len(c.Documents) != 192 {
		t.Fatalf("documents = %d; want 192", len(c.Documents))
	}
	if len(c.Queries) != 64 {
		t.Fatalf("queries = %d; want 64", len(c.Queries))
	}
	docIDs := make(map[string]bool, len(c.Documents))
	for _, d := range c.Documents {
		if docIDs[d.ID] {
			t.Fatalf("duplicate doc id %s", d.ID)
		}
		docIDs[d.ID] = true
		if d.Title == "" || d.TopicID == "" || d.GroupID == "" {
			t.Fatalf("incomplete document %+v", d)
		}
	}
	for _, q := range c.Queries {
		if len(q.Relevant) != 3 {
			t.Fatalf("query %s relevant = %d; want 3", q.ID, len(q.Relevant))
		}
		for _, id := range q.Relevant {
			if !docIDs[id] {
				t.Fatalf("query %s references unknown doc %s", q.ID, id)
			}
		}
		if loc := Locate(c.Topics, q.Text); !loc.Found || loc.GroupIndex < 0 {
			t.Fatalf("query %s not located to a group: %+v", q.ID, loc)
		}
	}
}

func TestBuildDeterministic(t *testing.T) {
	a := Build()
	b := Build()
	if len(a.Documents) != len(b.Documents) {
		t.Fatal("corpus length differs across builds")
	}
	for i := range a.Documents {
		if a.Documents[i] != b.Documents[i] {
			t.Fatalf("document %d differs across builds", i)
		}
	}
}

func TestLocateFreeText(t *testing.T) {
	topics := Topics()
	cases := []struct {
		text  string
		topic string
		group string
	}{
		{"HNSW 图索引的邻接表剪枝实践", "topic-vector-db", "sub-hnsw-g2"},
		{"如何做 JSON 映射文件的原子写入与回滚", "topic-persistence", ""},
		{"重建前对照和迁移门禁阈值判定", "topic-recall", "sub-gate-g1"},
	}
	for _, tc := range cases {
		loc := Locate(topics, tc.text)
		if !loc.Found {
			t.Fatalf("text %q not located", tc.text)
		}
		gotTopic := topics[loc.TopicIndex].ID
		if gotTopic != tc.topic {
			t.Fatalf("text %q topic = %s; want %s (loc=%+v)", tc.text, gotTopic, tc.topic, loc)
		}
		if tc.group != "" {
			gid := topics[loc.TopicIndex].Subs[loc.SubIndex].Groups[loc.GroupIndex].ID
			if gid != tc.group {
				t.Fatalf("text %q group = %s; want %s", tc.text, gid, tc.group)
			}
		}
	}
	if loc := Locate(topics, "完全无关的随机文本 xyz"); loc.Found {
		t.Fatalf("unmatched text should not locate, got %+v", loc)
	}
}
