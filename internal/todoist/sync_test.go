package todoist

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestVisibleTasksAfterProjectRemoval(t *testing.T) {
	for _, removed := range []Project{{ID: "p", IsArchived: true}, {ID: "p", IsDeleted: true}} {
		c, _ := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
			json.NewEncoder(w).Encode(map[string]any{
				"sync_token": "next",
				"projects":   []Project{removed},
				"items":      []Task{{ID: "moved", ProjectID: "q"}},
			})
		})
		st := SyncState{
			Token:    "start",
			Projects: []Project{{ID: "p"}, {ID: "q"}},
			Tasks: []Task{
				{ID: "hidden", ProjectID: "p"},
				{ID: "moved", ProjectID: "p"},
				{ID: "pending"},
			},
		}
		if err := c.Sync(t.Context(), &st); err != nil {
			t.Fatal(err)
		}
		got := st.VisibleTasks()
		if len(got) != 2 || got[0].ID != "moved" || got[1].ID != "pending" {
			t.Fatalf("visible tasks = %v, want moved and pending", got)
		}
		got[0].ID = "edited"
		// Restoring the project alone should bring its tasks back.
		st.Projects = append(st.Projects, Project{ID: "p"})
		if tasks := st.Snapshot().Tasks; len(tasks) != 3 || tasks[0].ID != "hidden" || tasks[1].ID != "moved" {
			t.Errorf("tasks after restoring project = %v", tasks)
		}
	}
}
