import type { MessageKey } from "./pt-BR";

export const en: Record<MessageKey, string> = {
  "app.name": "ETCD Studio",

  "topbar.toggleSidebar": "Show/hide sidebar",
  "topbar.togglePanel": "Show/hide bottom panel",
  "topbar.settings": "Preferences",

  "sidebar.connections": "Connections",
  "sidebar.empty": "No connections yet.",

  "tabs.welcome": "Home",
  "tabs.settings": "Preferences",
  "tabs.close": "Close tab",

  "welcome.title": "Welcome to ETCD Studio",
  "welcome.subtitle": "Manage etcd keys, environments and clusters safely.",
  "welcome.shortcuts": "Shortcuts",
  "welcome.openSettings": "Open preferences",
  "welcome.offline": "Works offline. No account, no external services.",

  "shortcut.toggleSidebar": "Sidebar",
  "shortcut.togglePanel": "Bottom panel",
  "shortcut.settings": "Preferences",
  "shortcut.closeTab": "Close tab",

  "settings.appearance": "Appearance",
  "settings.theme": "Theme",
  "settings.theme.system": "System",
  "settings.theme.studio-dark": "Studio Dark",
  "settings.theme.studio-light": "Studio Light",
  "settings.language": "Language",
  "settings.language.system": "System",
  "settings.language.pt-BR": "Português",
  "settings.language.en": "English",
  "settings.animations": "Animations",
  "settings.animations.hint": "Transitions and effects. Always off when the system asks for reduced motion.",
  "settings.layout": "Layout",
  "settings.layout.hint": "Size and state of the sidebar and bottom panel.",
  "settings.layout.reset": "Restore default layout",
  "settings.about": "About",
  "settings.about.version": "Version",
  "settings.about.system": "System",
  "settings.about.config": "Configuration",
  "settings.about.logs": "Logs",
  "settings.about.openLogs": "Open logs folder",

  "toast.saved": "Preferences saved",
  "toast.layoutReset": "Default layout restored",
  "toast.saveFailed": "Could not save preferences",
  "toast.openLogsFailed": "Could not open the logs folder",

  "panel.activity": "Activity",
  "panel.empty": "No activity in this session.",
  "panel.clear": "Clear",

  "status.noConnection": "Not connected",

  "error.internal": "Internal error",
  "error.invalid_argument": "Invalid value",
  "error.not_found": "Not found",
  "error.canceled": "Operation canceled",
  "error.unknown": "Unexpected error",
  "error.boundary": "Something went wrong in this area.",
  "error.retry": "Try again",
};
