import React from 'react';
import {
  Activity,
  AlertTriangle,
  Bell,
  Boxes,
  Check,
  CheckCircle2,
  Cloud,
  Compass,
  Copy,
  Cpu,
  Database,
  Download,
  Edit2,
  ExternalLink,
  FileCode2,
  FileText,
  Filter,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  Layers,
  Link2,
  Lock,
  Network,
  Play,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Server,
  Settings,
  Share2,
  ShieldCheck,
  Sliders,
  Terminal,
  Trash2,
  Upload,
  X,
  Zap,
} from 'lucide-react';

export const PLUGIN_ICON_MAP: Record<string, React.ComponentType<{ className?: string; size?: number }>> = {
  Activity,
  AlertTriangle,
  Bell,
  Boxes,
  Check,
  CheckCircle2,
  Cloud,
  Compass,
  Copy,
  Cpu,
  Database,
  Download,
  Edit2,
  ExternalLink,
  FileCode2,
  FileText,
  Filter,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  Layers,
  Link2,
  Lock,
  Network,
  Play,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Server,
  Settings,
  Share2,
  ShieldCheck,
  Sliders,
  Terminal,
  Trash2,
  Upload,
  X,
  Zap,
};

export function resolvePluginIcon(
  icon?: string | React.ComponentType<{ className?: string; size?: number }>,
  size = 13,
  className?: string
): React.ReactNode {
  if (!icon) return null;
  if (typeof icon === 'function') {
    return React.createElement(icon, { size, className });
  }
  const Mapped = PLUGIN_ICON_MAP[icon];
  if (Mapped) {
    return React.createElement(Mapped, { size, className });
  }
  return null;
}
