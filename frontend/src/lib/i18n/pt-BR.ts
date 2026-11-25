// Dicionário de referência. Toda chave daqui precisa existir em en.ts
// (o TypeScript e o teste i18n.test.ts garantem).
export const ptBR = {
  "app.name": "ETCD Studio",

  "topbar.toggleSidebar": "Mostrar/ocultar barra lateral",
  "topbar.togglePanel": "Mostrar/ocultar painel inferior",
  "topbar.settings": "Preferências",

  "sidebar.connections": "Conexões",
  "sidebar.empty": "Nenhuma conexão cadastrada ainda.",

  "tabs.welcome": "Início",
  "tabs.settings": "Preferências",
  "tabs.close": "Fechar aba",

  "welcome.title": "Bem-vindo ao ETCD Studio",
  "welcome.subtitle": "Gerencie chaves, ambientes e clusters etcd com segurança.",
  "welcome.shortcuts": "Atalhos",
  "welcome.openSettings": "Abrir preferências",
  "welcome.offline": "Funciona offline. Nenhuma conta, nenhum serviço externo.",

  "shortcut.toggleSidebar": "Barra lateral",
  "shortcut.togglePanel": "Painel inferior",
  "shortcut.settings": "Preferências",
  "shortcut.closeTab": "Fechar aba",

  "settings.appearance": "Aparência",
  "settings.theme": "Tema",
  "settings.theme.system": "Sistema",
  "settings.theme.studio-dark": "Studio Dark",
  "settings.theme.studio-light": "Studio Light",
  "settings.language": "Idioma",
  "settings.language.system": "Sistema",
  "settings.language.pt-BR": "Português",
  "settings.language.en": "English",
  "settings.animations": "Animações",
  "settings.animations.hint": "Transições e efeitos. Ficam desligadas se o sistema pedir menos movimento.",
  "settings.layout": "Layout",
  "settings.layout.hint": "Tamanho e estado da barra lateral e do painel inferior.",
  "settings.layout.reset": "Restaurar layout padrão",
  "settings.about": "Sobre",
  "settings.about.version": "Versão",
  "settings.about.system": "Sistema",
  "settings.about.config": "Configuração",
  "settings.about.logs": "Logs",
  "settings.about.openLogs": "Abrir pasta de logs",

  "toast.saved": "Preferências salvas",
  "toast.layoutReset": "Layout padrão restaurado",
  "toast.saveFailed": "Não foi possível salvar as preferências",
  "toast.openLogsFailed": "Não foi possível abrir a pasta de logs",

  "panel.activity": "Atividade",
  "panel.empty": "Nenhuma atividade nesta sessão.",
  "panel.clear": "Limpar",

  "status.noConnection": "Sem conexão",

  "error.internal": "Erro interno",
  "error.invalid_argument": "Valor inválido",
  "error.not_found": "Não encontrado",
  "error.canceled": "Operação cancelada",
  "error.unknown": "Erro inesperado",
  "error.boundary": "Algo deu errado nesta área.",
  "error.retry": "Tentar de novo",
} as const;

export type MessageKey = keyof typeof ptBR;
