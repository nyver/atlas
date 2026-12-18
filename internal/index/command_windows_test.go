package index

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandRegistryFollowsIndexEvents(t *testing.T) {
	w, home := indexedFixture(t, false)
	service := Start(t.Context(), "commands", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)
	if entries := service.Commands(); len(entries) != 0 {
		t.Fatalf("empty vault commands: %+v", entries)
	}
	const name = "Команды/Обзор.md"
	writeNote(t, w, name, "---\nname: Architecture Review\nscope: current-folder\nprovider: local\nmode: review\n---\nПроверь архитектуру.")
	service.Notify(name)
	waitIndex(t, func() bool {
		entries := service.Commands()
		return len(entries) == 1 && entries[0].Path == name && entries[0].Command.Name == "Architecture Review" &&
			entries[0].Command.Reason == "" && entries[0].Command.Prompt == "Проверь архитектуру."
	})
	writeNote(t, w, name, "---\nname: Переименованная\nscope: vault\nprovider: local\nmode: question\n---\nНовый промпт.")
	service.Notify(name)
	waitIndex(t, func() bool {
		entries := service.Commands()
		return len(entries) == 1 && entries[0].Command.Name == "Переименованная" && entries[0].Command.Prompt == "Новый промпт."
	})
	writeNote(t, w, "Команды/Сломанная.md", "---\nname: X\nscope: vault\nprovider: local\nmode: review\n---\n")
	service.Notify("Команды/Сломанная.md")
	waitIndex(t, func() bool {
		entries := service.Commands()
		return len(entries) == 2 && entries[1].Command.Reason == "пустой промпт"
	})
	if err := os.Remove(filepath.Join(w.RootPath, filepath.FromSlash(name))); err != nil {
		t.Fatal(err)
	}
	service.Notify(name)
	waitIndex(t, func() bool {
		entries := service.Commands()
		return len(entries) == 1 && entries[0].Path == "Команды/Сломанная.md"
	})
}
