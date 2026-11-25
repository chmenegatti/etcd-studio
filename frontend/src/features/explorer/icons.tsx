import { Copy, ExternalLink, FolderOpen, Pin, RefreshCw, Star } from "lucide-react";

const cls = "h-3.5 w-3.5";
export const treeIcons = {
  open: <ExternalLink className={cls} />,
  dir: <FolderOpen className={cls} />,
  refresh: <RefreshCw className={cls} />,
  copy: <Copy className={cls} />,
  star: <Star className={cls} />,
  pin: <Pin className={cls} />,
};
