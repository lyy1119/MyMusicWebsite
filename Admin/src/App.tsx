import { createBrowserRouter, RouterProvider } from 'react-router-dom';
import { detectBasename } from './utils/basePath';
import { AppLayout } from './components/AppLayout';
import { RequireAuth } from './components/RequireAuth';
import { AuditLogsPage } from './pages/AuditLogsPage';
import { DashboardPage } from './pages/DashboardPage';
import { JobsPage } from './pages/JobsPage';
import { LibraryPage } from './pages/LibraryPage';
import { LoginPage } from './pages/LoginPage';
import { NotFoundPage } from './pages/NotFoundPage';
import { RegistrationsPage } from './pages/RegistrationsPage';
import { SettingsPage } from './pages/SettingsPage';
import { UploadPage } from './pages/UploadPage';
import { UsersPage } from './pages/UsersPage';

const router = createBrowserRouter(
  [
    { path: '/login', element: <LoginPage /> },
    {
      element: <RequireAuth />,
      children: [
        {
          element: <AppLayout />,
          children: [
            { index: true, element: <DashboardPage /> },
            { path: 'upload', element: <UploadPage /> },
            { path: 'library', element: <LibraryPage /> },
            { path: 'registrations', element: <RegistrationsPage /> },
            { path: 'users', element: <UsersPage /> },
            { path: 'settings', element: <SettingsPage /> },
            { path: 'audit', element: <AuditLogsPage /> },
            { path: 'jobs', element: <JobsPage /> },
          ],
        },
      ],
    },
    { path: '*', element: <NotFoundPage /> },
  ],
  { basename: detectBasename() || '/' },
);

export default function App() {
  return <RouterProvider router={router} />;
}
