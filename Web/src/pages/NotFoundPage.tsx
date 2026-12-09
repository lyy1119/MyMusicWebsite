import { Link } from 'react-router-dom';
import { EmptyState } from '../components/Feedback';

export function NotFoundPage() {
  return (
    <section className="page">
      <EmptyState
        title="页面不存在"
        description="链接可能已失效，或地址输入有误。"
        action={
          <Link to="/songs" className="btn btn--primary">
            回到资料库
          </Link>
        }
      />
    </section>
  );
}
