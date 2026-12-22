import './VersionFooter.css';

export function VersionFooter() {
  return <footer className="version-footer">前端版本 {import.meta.env.VITE_APP_VERSION || 'dev'}</footer>;
}
