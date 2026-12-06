import { Archive, BookText, Share2, LayoutTemplate, SquareTerminal, GitCommitVertical, History, Download, GitCompare, Upload, Search, Copy, CopyPlus, FolderInput, PencilLine, ExternalLink, FilePlus2, FolderOpen, FolderPlus, Pin, RefreshCw, Star, Trash2 } from "lucide-react";

const cls = "h-3.5 w-3.5";
export const treeIcons = {
  open: <ExternalLink className={cls} />,
  dir: <FolderOpen className={cls} />,
  refresh: <RefreshCw className={cls} />,
  copy: <Copy className={cls} />,
  star: <Star className={cls} />,
  pin: <Pin className={cls} />,
  add: <FilePlus2 className={cls} />,
  addDir: <FolderPlus className={cls} />,
  duplicate: <CopyPlus className={cls} />,
  delete: <Trash2 className={cls} />,
  rename: <PencilLine className={cls} />,
  move: <FolderInput className={cls} />,
  search: <Search className={cls} />,
  compare: <GitCompare className={cls} />,
  export: <Download className={cls} />,
  backup: <Archive className={cls} />,
  import: <Upload className={cls} />,
  timeline: <GitCommitVertical className={cls} />,
  changes: <History className={cls} />,
  terminal: <SquareTerminal className={cls} />,
  template: <LayoutTemplate className={cls} />,
  doc: <BookText className={cls} />,
  deps: <Share2 className={cls} />,
};
