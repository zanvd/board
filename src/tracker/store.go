package tracker

type Store interface {
	View(fn func(Tx) error) error
	Update(fn func(Tx) error) error
}

type Tx interface {
	LoadProjects() ([]Project, error)
	SaveProject(Project) error
	DeleteProject(key string) error
	LoadTasks(projectKey string) ([]Task, error)
	SaveTask(Task) error
	DeleteTask(id string) error
	AddComment(taskID string, c Comment) (id int64, err error)
	UpdateComment(c Comment) error
	DeleteComment(id int64) error
}
