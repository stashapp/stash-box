import type { FC } from "react";
import { Navigate, Route, Routes, useParams } from "react-router-dom";

import { ErrorMessage, LoadingIndicator } from "src/components/fragments";
import Title from "src/components/title";
import { useScene } from "src/graphql";
import { sceneHref } from "src/utils";
import { SceneFingerprintClustersPage } from "./fingerprintClusters/SceneFingerprintClustersPage";
import Scene from "./Scene";
import SceneAdd from "./SceneAdd";
import SceneDelete from "./SceneDelete";
import SceneEdit from "./SceneEdit";
import SceneMerge from "./SceneMerge";
import Scenes from "./Scenes";

const SceneLoader: FC = () => {
  const { id } = useParams();
  const { loading, data } = useScene({ id: id ?? "id" }, !id);

  if (loading) return <LoadingIndicator message="Loading scene..." />;

  if (!id) return <ErrorMessage error="Scene ID is missing" />;

  const scene = data?.findScene;
  if (!scene) return <ErrorMessage error="Scene not found." />;
  if (scene.id !== id) return <Navigate to={sceneHref(scene)} replace />;

  return (
    <Routes>
      <Route
        path="/merge"
        element={
          <>
            <Title page={`Merge Into "${scene.title}"`} />
            <SceneMerge key={scene.id} scene={scene} />
          </>
        }
      />
      <Route
        path="/delete"
        element={
          <>
            <Title page={`Delete Scene "${scene.title}"`} />
            <SceneDelete scene={scene} />
          </>
        }
      />
      <Route
        path="/edit"
        element={
          <>
            <Title page={`Edit Scene "${scene.title}"`} />
            <SceneEdit scene={scene} />
          </>
        }
      />
      <Route
        path="/fingerprints"
        element={
          <>
            <Title page={`Fingerprint Clusters "${scene.title}"`} />
            <SceneFingerprintClustersPage scene={scene} />
          </>
        }
      />
      <Route
        path="/"
        element={
          <>
            <Title page={`"${scene.title}"`} />
            <Scene scene={scene} />
          </>
        }
      />
    </Routes>
  );
};

const SceneRoutes: FC = () => (
  <Routes>
    <Route
      path="/add"
      element={
        <>
          <Title page="Add Scene" />
          <SceneAdd />
        </>
      }
    />
    <Route
      path="/"
      element={
        <>
          <Title page="Scenes" />
          <Scenes />
        </>
      }
    />
    <Route path="/:id/*" element={<SceneLoader />} />
  </Routes>
);

export default SceneRoutes;
