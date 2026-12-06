import { Activity, Share2, SquareTerminal, Copy, CopyPlus, Download, BookText, GitCompare, Info, Layers, Pencil, Plug, ServerCog, Star, Trash2, Unplug } from "lucide-react";

const cls = "h-3.5 w-3.5";
export const menuIcons = {
  connect: <Plug className={cls} />,
  disconnect: <Unplug className={cls} />,
  overview: <Info className={cls} />,
  compare: <GitCompare className={cls} />,
  admin: <ServerCog className={cls} />,
  monitor: <Activity className={cls} />,
  terminal: <SquareTerminal className={cls} />,
  edit: <Pencil className={cls} />,
  duplicate: <CopyPlus className={cls} />,
  favorite: <Star className={cls} />,
  copy: <Copy className={cls} />,
  export: <Download className={cls} />,
  delete: <Trash2 className={cls} />,
  workspace: <Layers className={cls} />,
  docs: <BookText className={cls} />,
  deps: <Share2 className={cls} />,
};
